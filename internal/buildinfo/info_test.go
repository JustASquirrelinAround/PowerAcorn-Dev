package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestVersion(t *testing.T) {
	if version(nil) != baseVersion {
		t.Fatal("expected a plain version without build information")
	}
	for _, test := range []struct{ revision, modified, suffix string }{
		{"", "false", ""},
		{"invalid", "true", ""},
		{"012345678901234567890123456789012345678x", "false", ""},
		{"0123456789abcdef0123456789abcdef01234567", "false", "+0123456789ab"},
		{"0123456789abcdef0123456789abcdef01234567", "true", "+0123456789ab.dirty"},
	} {
		info := &debug.BuildInfo{Settings: []debug.BuildSetting{
			{Key: "vcs.modified", Value: test.modified},
			{Key: "vcs.revision", Value: test.revision},
		}}
		if got := version(info); got != baseVersion+test.suffix {
			t.Errorf("revision %q modified %s yielded %q", test.revision, test.modified, got)
		}
	}
}
