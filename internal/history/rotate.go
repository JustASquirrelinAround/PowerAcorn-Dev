package history

import (
	"context"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"syscall"
)

// RotateRoute changes only the encryption of the existing SMTP profile.
// Preserve its revision so queued notifications stay bound to that profile.
// No migrations, credentials in responses, mail workers or network access.
func RotateRoute(ctx context.Context, path string, current, next cipher.AEAD) error {
	invalid := errors.New("cannot verify SMTP credential storage")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Nlink != 1 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return invalid
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw&_pragma=trusted_schema(OFF)&_pragma=synchronous(FULL)"}
	db, err := sql.Open("sqlite3", uri.String())
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var rev string
	var record []byte
	err = tx.QueryRowContext(ctx, "SELECT revision,sealed FROM smtp_route WHERE id=1").Scan(&rev, &record)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || len(record) > 32768 {
		return invalid
	}
	aad := routeAAD(rev)
	plain, err := current.Open(nil, nil, record, aad)
	if err != nil && next != nil {
		plain, err = next.Open(nil, nil, record, aad)
		next = nil // An interrupted rotation already committed the new profile.
	}
	if err != nil {
		return invalid
	}
	defer clear(plain)
	var req MailRequest
	if json.Unmarshal(plain, &req) != nil || !req.Valid() || req.Revision != rev || (req.Action != "save" && req.Action != "disable") {
		return invalid
	}
	if next == nil {
		return nil
	}
	sealed := next.Seal(nil, nil, plain, aad) // #nosec G407 -- GCMWithRandomNonce prepends its own nonce.
	result, err := tx.ExecContext(ctx, "UPDATE smtp_route SET sealed=? WHERE id=1 AND revision=? AND sealed=?", sealed, rev, record)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return invalid
	}
	return tx.Commit()
}
