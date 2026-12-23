package setup

import (
	"bufio"
	"fmt"
	"net"
	"slices"
	"testing"
)

func TestReadOnlyCapabilities(t *testing.T) {
	for _, mismatch := range []bool{false, true} {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			sc := bufio.NewScanner(b)
			if sc.Scan() && sc.Text() == "LIST CMD rack" {
				fmt.Fprint(b, "BEGIN LIST CMD rack\nCMD rack beeper.mute\nCMD rack vendor.private\nEND LIST CMD rack\n")
			}
			if sc.Scan() && sc.Text() == "LIST RW rack" {
				id := "rack"
				if mismatch {
					id = "other"
				}
				fmt.Fprintf(b, "BEGIN LIST RW rack\nRW rack ups.id \"private\"\nRW %s input.transfer.high \"140\"\nEND LIST RW rack\n", id)
			}
		}()
		caps, err := inspectCapabilities(a, "rack")
		_ = a.Close()
		if mismatch {
			if err == nil {
				t.Fatal("accepted other UPS")
			}
			continue
		}
		if err != nil || !slices.Equal(caps.Commands, []string{"beeper.mute"}) || !slices.Equal(caps.Settings, []string{"input.transfer.high"}) {
			t.Fatal(caps, err)
		}
	}
}
