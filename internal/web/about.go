package web

import (
	"os"
	"runtime/debug"
	"strconv"
	"strings"

	"poweracorn/internal/buildinfo"
)

type aboutInfo struct {
	buildinfo.Info
	Distribution string                `json:"distribution,omitempty"`
	Kernel       string                `json:"kernel,omitempty"`
	Revision     string                `json:"revision,omitempty"`
	Components   []buildinfo.Component `json:"components"`
}

// Read just the display name. os-release is data, never shell input.
func distribution(data string) string {
	for line := range strings.Lines(data) {
		if name, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			name = strings.TrimSpace(name)
			if strings.HasPrefix(name, "\"") {
				decoded, _ := strconv.Unquote(name)
				return decoded
			}
			return strings.Trim(name, "'")
		}
	}
	return ""
}

func about() aboutInfo {
	info, _ := debug.ReadBuildInfo()
	out := aboutInfo{Info: buildinfo.Current(), Components: buildinfo.Components(info)}
	if info != nil {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				out.Revision = setting.Value
			}
		}
	}
	osRelease, err := os.ReadFile("/etc/os-release")
	if err != nil {
		osRelease, _ = os.ReadFile("/usr/lib/os-release")
	}
	out.Distribution = distribution(string(osRelease))
	kernel, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	out.Kernel = strings.TrimSpace(string(kernel))
	return out
}
