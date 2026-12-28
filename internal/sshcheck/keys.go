package sshcheck

import (
	"context"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"syscall"

	"golang.org/x/crypto/ssh"
	"poweracorn/internal/secret"
	"poweracorn/internal/tempfiles"
)

const MasterPath = "/etc/poweracorn-credentials/ssh-master.key"
const maxRecords = 192
const maxVaultSize = 96 << 10
const vaultKeyID = "ssh-master-v1"

type KeyAction string

const SudoKeyPurpose = "sudo-list"

const (
	TestPermission  KeyAction = "test-permission"
	TestLogin       KeyAction = "test-login"
	Discover        KeyAction = "discover"
	Discovered      Result    = "discovered"
	KeyImport       KeyAction = "import"
	KeyStatus       KeyAction = "status"
	KeyCreate       KeyAction = "create"
	KeyRemove       KeyAction = "remove"
	KeyAuthenticate KeyAction = "authenticate"
	KeyCheckCommand KeyAction = "check-command"
)

const (
	KeyReady         Result = "key-ready"
	KeyMissing       Result = "key-missing"
	KeyRemoved       Result = "key-removed"
	KeyChanged       Result = "key-changed"
	VaultUnavailable Result = "key-store-unavailable"
	VaultFull        Result = "key-store-full"
	Authenticated    Result = "authenticated"
	AuthUnconfirmed  Result = "authentication-unconfirmed"
)

type Account struct {
	Target
	User string `json:"user"`
}

var username = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,63}$`)

// ValidDraft accepts an unpinned mapping for storage only. Network and
// credential operations must continue to require Valid.
func (account Account) ValidDraft() bool {
	_, ok := endpoint(account.Target.Endpoint)
	return ok && username.MatchString(account.User) &&
		(account.Target.Fingerprint == "" || ValidFingerprint(account.Target.Fingerprint))
}

func (account Account) Valid() bool {
	return account.Target.Valid() && username.MatchString(account.User)
}

type KeyRequest struct {
	Account
	Action   KeyAction `json:"action"`
	Expected string    `json:"expected,omitempty"`
	Purpose  string    `json:"purpose,omitempty"`
	Draft    string    `json:"draft,omitempty"`
	Secret   []byte    `json:"-"` // Only the private IPC codec may serialize this input.
}

func (request KeyRequest) Valid() bool {
	if request.Action == Discover {
		return request.Account.ValidDraft() && request.Fingerprint == "" && request.Purpose == "" && request.Expected == "" && request.Draft == "" && request.Secret == nil
	}
	if !request.Account.Valid() {
		return false
	}
	if request.Action == KeyImport {
		return request.Purpose == "" && request.Expected == "" && request.Draft == "" && len(request.Secret) == ed25519.SeedSize
	}
	if request.Purpose == PasswordPurpose {
		return request.validPasswordAction()
	}
	if request.Secret != nil || (request.Purpose != "" && request.Purpose != SudoKeyPurpose) {
		return false
	}
	if request.Action == KeyAuthenticate && request.Purpose == SudoKeyPurpose {
		_, ok := SudoTarget(request.Draft)
		return ok && ValidFingerprint(request.Expected)
	}
	if request.Draft != "" {
		return false
	}
	switch request.Action {
	case KeyStatus, KeyCreate:
		return request.Expected == ""
	case KeyRemove, KeyAuthenticate:
		return ValidFingerprint(request.Expected)
	default:
		return false
	}
}

type KeyReply struct {
	Permission          Permission `json:"permission,omitempty"`
	KeyboardInteractive bool       `json:"keyboardInteractive,omitempty"`
	Revision            string     `json:"revision,omitempty"`
	Result              Result     `json:"result"`
	PublicKey           string     `json:"publicKey,omitempty"`
	Fingerprint         string     `json:"fingerprint,omitempty"`
}

func (reply KeyReply) Valid() bool {
	switch reply.Permission {
	case "":
	case Allowed, Executable, Unconfirmed, NeedsPassword, SudoUnverified:
		if reply.Result != Authenticated {
			return false
		}
	default:
		return false
	}
	if reply.KeyboardInteractive && reply.Result != Authenticated {
		return false
	}
	if reply.Result == PasswordReady {
		return validPasswordRevision(reply.Revision) && reply.PublicKey == "" && reply.Fingerprint == ""
	}
	if reply.Revision != "" {
		return false
	}
	switch reply.Result {
	case Discovered:
		return ValidFingerprint(reply.Fingerprint) && reply.PublicKey == ""
	case KeyReady:
		key, comment, options, rest, err := ssh.ParseAuthorizedKey([]byte(reply.PublicKey))
		return err == nil && key.Type() == ssh.KeyAlgoED25519 && comment == "" &&
			len(options) == 0 && len(rest) == 0 && string(ssh.MarshalAuthorizedKey(key)) == reply.PublicKey+"\n" &&
			reply.Fingerprint == ssh.FingerprintSHA256(key)
	case KeyMissing, KeyRemoved, KeyChanged, VaultUnavailable, VaultFull,
		Authenticated, AuthUnconfirmed, PasswordNotOffered, KeyOnly,
		FurtherAuth, UnsupportedPrompt, PasswordInterrupted, AuthTimeout, HandshakeFailed, SudoListed, SudoUnconfirmed, Changed, Unavailable, Denied, Busy:
		return reply.PublicKey == "" && reply.Fingerprint == ""
	default:
		return false
	}
}

// Vault is owned by automation. IPC serializes mutations and network checks. Status reads may overlap them.
type Vault struct {
	dir      string
	seal     cipher.AEAD
	approved func(Target) bool
	probe    func(context.Context, Target, string, ssh.Signer) Result
}

type keyDocument struct {
	Version int               `json:"version"`
	KeyID   string            `json:"keyId"`
	Records map[string][]byte `json:"records"`
}

func OpenVault(dir string) *Vault {
	tempfiles.Sweep(dir, ".ssh-keys-")
	vault := &Vault{dir: dir, approved: HostApprovals().Approved, probe: authenticate}
	master, err := secret.ActiveMaster(MasterPath, 0)
	if err == nil {
		vault.seal, _ = secret.Cipher(master)
		clear(master)
	}
	return vault
}

func (account Account) binding() string {
	value := sha256.Sum256([]byte(account.Endpoint + "\x00" + account.User + "\x00" + account.Fingerprint))
	return hex.EncodeToString(value[:])
}

func keyAAD(binding string) []byte {
	return []byte("poweracorn:ssh:ed25519:" + vaultKeyID + ":" + binding)
}

func (v *Vault) Handle(ctx context.Context, request KeyRequest) KeyReply {
	result := func(value Result) KeyReply { return KeyReply{Result: value} }
	if !request.Valid() {
		return result(Denied)
	}
	if request.Action == Discover {
		return discover(ctx, request.Account)
	}
	if request.Action == TestLogin || request.Action == TestPermission {
		// First use has no saved grant yet. Respect an explicit host policy.
		// Only the supplied secret may be tried, never a stored credential.
		if allowed, manual := HostApprovals().Access(request.Target); manual && !allowed {
			return result(Denied)
		}
		return checkLoginCommand(ctx, request.Account, request.Secret, request.Draft)
	}
	if v.seal == nil {
		return result(VaultUnavailable)
	}
	if (request.Action == KeyImport || request.Action == KeyCreate || request.Action == KeyAuthenticate || request.Action == KeyCheckCommand) && !v.approved(request.Target) {
		return result(Denied)
	}
	binding := request.Account.binding()
	if request.Purpose != "" {
		// Keep password and sudo checks isolated from existing login-only credentials.
		scoped := sha256.Sum256([]byte(request.Purpose + ":" + binding))
		binding = hex.EncodeToString(scoped[:])
	}
	document, err := v.load()
	if err != nil {
		return result(VaultUnavailable)
	}
	if request.Purpose == PasswordPurpose {
		return v.password(ctx, document, binding, request)
	}
	encrypted, exists := document.Records[binding]
	if exists && request.Action == KeyImport {
		return result(KeyChanged)
	}
	if !exists {
		if request.Action != KeyCreate && request.Action != KeyImport {
			return result(KeyMissing)
		}
		if len(document.Records) >= maxRecords {
			return result(VaultFull)
		}
		var private ed25519.PrivateKey
		if request.Action == KeyImport {
			private = ed25519.NewKeyFromSeed(request.Secret)
		} else {
			_, private, err = ed25519.GenerateKey(rand.Reader)
			if err != nil {
				return result(VaultUnavailable)
			}
		}
		defer clear(private)
		seed := private.Seed()
		defer clear(seed)
		document.Records[binding] = v.seal.Seal(nil, nil, seed, keyAAD(binding)) // #nosec G407 -- NewGCMWithRandomNonce generates and prepends a fresh nonce.
		if err := v.save(document); err != nil {
			return result(VaultUnavailable)
		}
		key, err := ssh.NewPublicKey(private.Public())
		if err != nil {
			return result(VaultUnavailable)
		}
		return publicReply(key)
	}
	seed, err := v.seal.Open(nil, nil, encrypted, keyAAD(binding))
	if err != nil || len(seed) != ed25519.SeedSize {
		clear(seed)
		return result(VaultUnavailable)
	}
	defer clear(seed)
	private := ed25519.NewKeyFromSeed(seed)
	defer clear(private)
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		return result(VaultUnavailable)
	}
	if request.Expected != "" && request.Expected != ssh.FingerprintSHA256(signer.PublicKey()) {
		return result(KeyChanged)
	}
	switch request.Action {
	case KeyRemove:
		delete(document.Records, binding)
		if err := v.save(document); err != nil {
			return result(VaultUnavailable)
		}
		return result(KeyRemoved)
	case KeyAuthenticate:
		if request.Purpose == SudoKeyPurpose {
			target, _ := SudoTarget(request.Draft) // Valid has checked the draft.
			return result(connect(ctx, request.Target, request.User, &signingProof{Signer: signer}, target))
		}
		return result(v.probe(ctx, request.Target, request.User, signer))
	default:
		return publicReply(signer.PublicKey())
	}
}

func publicReply(key ssh.PublicKey) KeyReply {
	public := ssh.MarshalAuthorizedKey(key)
	return KeyReply{Result: KeyReady, PublicKey: string(public[:len(public)-1]), Fingerprint: ssh.FingerprintSHA256(key)}
}

func (v *Vault) load() (keyDocument, error) {
	path := filepath.Join(v.dir, "ssh-keys.json")
	doc := keyDocument{Version: 1, KeyID: vaultKeyID, Records: make(map[string][]byte)}
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 -- Fixed file name within automation's state directory.
	if os.IsNotExist(err) {
		return doc, nil
	}
	if err != nil {
		return doc, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 1 || int64(info.Sys().(*syscall.Stat_t).Uid) != int64(os.Geteuid()) {
		return doc, errors.New("invalid SSH vault permissions")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxVaultSize+1))
	if err != nil || len(data) > maxVaultSize {
		return doc, errors.New("could not read SSH vault")
	}
	doc = keyDocument{}
	if err := json.Unmarshal(data, &doc); err != nil {
		return doc, err
	}
	if doc.Version != 1 || doc.KeyID != vaultKeyID || doc.Records == nil || len(doc.Records) > maxRecords {
		return doc, errors.New("invalid SSH vault format")
	}
	return doc, nil
}

func (v *Vault) save(doc keyDocument) error {
	file, err := os.CreateTemp(v.dir, ".ssh-keys-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	encoded, err := json.Marshal(doc)
	if err != nil || len(encoded) > maxVaultSize {
		return errors.New("invalid SSH vault size")
	}
	if _, err := file.Write(encoded); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(v.dir, "ssh-keys.json")); err != nil {
		return err
	}
	return v.syncDir()
}

func (v *Vault) syncDir() error {
	dir, err := os.Open(v.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
