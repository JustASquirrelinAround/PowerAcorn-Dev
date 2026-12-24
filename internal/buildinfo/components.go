package buildinfo

import (
	_ "embed"
	"encoding/json"
	"runtime/debug"
	"strings"
)

//go:embed dashboard.json
var dashboard []byte

type Component struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	License string `json:"license"`
	Group   string `json:"group"`
}

func Components(build *debug.BuildInfo) []Component {
	var components []Component
	if err := json.Unmarshal(dashboard, &components); err != nil {
		panic(err) // invalid embedded build input
	}
	for i := range components {
		components[i].Group = "Dashboard"
	}
	if build == nil {
		return components
	}
	components = append(components, Component{"Go", build.GoVersion, "BSD-3-Clause", "Server"})
	for _, mod := range build.Deps {
		if mod.Replace != nil {
			mod = mod.Replace
		}
		license := "Unknown"
		switch {
		case strings.HasPrefix(mod.Path, "golang.org/x/"):
			license = "BSD-3-Clause"
		case mod.Path == "github.com/ncruces/go-sqlite3", mod.Path == "github.com/ncruces/julianday":
			license = "MIT"
		case mod.Path == "github.com/ncruces/go-sqlite3-wasm/v6":
			license = "MIT-0"
			// Checked against sqlite_version() in the linked driver test.
			components = append(components, Component{"SQLite", "3.55.0", "Public domain", "Server"})
		}
		components = append(components, Component{mod.Path, mod.Version, license, "Server"})
	}
	return components
}
