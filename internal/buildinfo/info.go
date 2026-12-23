package buildinfo

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"sync"
)

// Preview bundles set this to the packaged version at link time.
var baseVersion = "0.1.0-dev"

func version(build *debug.BuildInfo) string {
	if build == nil {
		return baseVersion
	}
	var revision string
	var modified bool
	for _, setting := range build.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	if len(revision) != 40 && len(revision) != 64 {
		return baseVersion
	}
	if _, err := hex.DecodeString(revision); err != nil {
		return baseVersion
	}
	label := baseVersion + "+" + revision[:12]
	if modified {
		label += ".dirty"
	}
	return label
}

type Info struct {
	Version      string `json:"version"`
	Architecture string `json:"architecture"`
	Toolchain    string `json:"toolchain"`
	SHA256       string `json:"sha256,omitempty"`
}

// Version is safe to render on the monitor without hashing the executable.
var Version = sync.OnceValue(func() string {
	build, _ := debug.ReadBuildInfo()
	return version(build)
})

// Current identifies the running executable, including after an installer replaces its path.
var Current = sync.OnceValue(func() Info {
	info := Info{Version: Version(), Architecture: runtime.GOOS + "/" + runtime.GOARCH, Toolchain: runtime.Version()}
	file, err := os.Open("/proc/self/exe")
	if err != nil {
		return info
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err == nil {
		info.SHA256 = hex.EncodeToString(hash.Sum(nil))
	}
	return info
})
