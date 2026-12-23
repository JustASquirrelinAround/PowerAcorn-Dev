package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveApplication(t *testing.T) {
	if run(t.Context(), []string{"uninstall"}) == nil {
		t.Fatal("missing confirmation")
	}
	root := t.TempDir()
	write := func(name string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pending := "var/lib/poweracorn-setup/pending-native"
	keep := []string{"etc/nut/ups.conf", "etc/systemd/system/nut-monitor.service", "etc/poweracorn-generation", "var/lib/poweracorn-automation/devices.db"}
	for _, file := range keep {
		write(file)
	}
	binary := "usr/bin/poweracorn"
	service := "etc/systemd/system/poweracorn-web.service"
	write(binary)
	write(service)
	write(pending)
	var calls []string
	stub := func(args ...string) error { calls = append(calls, strings.Join(args, " ")); return nil }
	if removeApplication(root, stub) == nil || len(calls) > 0 {
		t.Fatal("setup was pending")
	}
	if err := os.Remove(filepath.Join(root, pending)); err != nil {
		t.Fatal(err)
	}
	if err := removeApplication(root, stub); err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, ",") != "stop poweracorn-web.service,disable poweracorn-web.service,daemon-reload" {
		t.Fatal(calls)
	}
	for _, file := range keep {
		if data, err := os.ReadFile(filepath.Join(root, file)); err != nil || string(data) != "fixture" {
			t.Fatal(file)
		}
	}
	for _, file := range []string{binary, service} {
		if _, err := os.Stat(filepath.Join(root, file)); !os.IsNotExist(err) {
			t.Fatal(file)
		}
	}
}
