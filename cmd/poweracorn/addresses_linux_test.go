package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestPrivacyRotationDoesNotChangeCertificate(t *testing.T) {
	fixed := "fd000000000000000000000000000001 02 40 00 80 eth0\n"
	for _, flag := range []string{"01", "41", "20", "08", "40"} {
		for _, suffix := range []string{"2", "3"} {
			addresses, err := stableIPv6(strings.NewReader(fixed + "20010db800000000000000000000000" + suffix + " 02 40 00 " + flag + " eth0\nfe800000000000000000000000000001 02 40 20 80 eth0\n"))
			if err != nil || !reflect.DeepEqual(addresses, map[string]bool{"fd00::1": true}) {
				t.Fatal(addresses, err)
			}
		}
	}
	if _, err := stableIPv6(strings.NewReader("incomplete")); err == nil {
		t.Fatal("accepted broken address table")
	}
}
