package buildinfo

import (
	"database/sql"
	"runtime/debug"
	"testing"

	_ "github.com/ncruces/go-sqlite3/driver"
)

func TestShippedComponents(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var sqlite string
	if err := db.QueryRow("SELECT sqlite_version()").Scan(&sqlite); err != nil {
		t.Fatal(err)
	}
	info := &debug.BuildInfo{GoVersion: "go1.27.5", Deps: []*debug.Module{
		{Path: "github.com/ncruces/go-sqlite3-wasm/v6", Version: "v6.8.35500"},
		{Path: "golang.org/x/crypto", Version: "v0.62.0"},
	}}
	found := map[string]Component{}
	for _, part := range Components(info) {
		if part.Name == "" || part.Version == "" || part.License == "" || part.License == "Unknown" {
			t.Errorf("incomplete entry: %v", part)
		}
		found[part.Name] = part
	}
	if found["SQLite"].Version != sqlite || found["golang.org/x/crypto"].Version != "v0.62.0" ||
		found["react"].Group != "Dashboard" || found["sonner"].License != "MIT" || found["@playwright/test"].Name != "" {
		t.Fatalf("unexpected inventory for SQLite %s: %v", sqlite, found)
	}
}
