// Package tempfiles removes only abandoned PowerAcorn transaction files.
package tempfiles

import (
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Sweep is best effort. Leave active, linked, foreign and unrelated files alone.
func Sweep(dir string, prefixes ...string) {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || !trusted(info) {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	d, err := root.Open(".")
	if err != nil {
		return
	}
	defer d.Close()
	current, err := d.Stat()
	if err != nil || !os.SameFile(current, info) {
		return
	}
	names, _ := d.Readdirnames(4096)
	for _, name := range names {
		for _, prefix := range prefixes {
			suffix, ok := strings.CutPrefix(name, prefix)
			if !ok {
				continue
			}
			if _, err := strconv.ParseUint(suffix, 10, 32); err != nil {
				continue
			}
			entry, err := root.Lstat(name)
			if err == nil && entry.Mode().IsRegular() && trusted(entry) && entry.Sys().(*syscall.Stat_t).Nlink == 1 && time.Since(entry.ModTime()) > 24*time.Hour {
				_ = root.Remove(name)
			}
		}
	}
}
func trusted(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && info.Mode().Perm()&0022 == 0
}

// SweepNative only removes abandoned staging directories. An interrupted
// journal and every operator backup live outside this namespace.
func SweepNative(dir string) {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || !trusted(info) || info.Mode().Perm() != 0700 {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	d, err := root.Open(".")
	if err != nil {
		return
	}
	defer d.Close()
	names, _ := d.Readdirnames(4096)
	for _, name := range names {
		suffix, ok := strings.CutPrefix(name, ".native-")
		if !ok {
			continue
		}
		if _, err := strconv.ParseUint(suffix, 10, 32); err != nil {
			continue
		}
		entry, err := root.Lstat(name)
		if err != nil || !entry.IsDir() || entry.Mode().Perm() != 0700 || !trusted(entry) || time.Since(entry.ModTime()) < 24*time.Hour {
			continue
		}
		stage, err := root.OpenRoot(name)
		if err != nil {
			continue
		}
		empty := clearStage(stage, entry)
		if err := stage.Close(); err == nil && empty {
			_ = root.Remove(name)
		}
	}
}

func clearStage(stage *os.Root, entry os.FileInfo) bool {
	d, err := stage.Open(".")
	if err != nil {
		return false
	}
	defer d.Close()
	if info, e := d.Stat(); e != nil || !os.SameFile(info, entry) {
		return false
	}
	names, err := d.Readdirnames(13)
	if err != nil && err != io.EOF || len(names) > 12 {
		return false
	}
	for _, name := range names {
		switch strings.TrimSuffix(name, ".sha256") {
		case "nut.conf", "ups.conf", "upsd.conf", "upsd.users", "upsmon.conf":
		default:
			if name != "token" && name != "source" {
				return false
			}
		}
		file, e := stage.Lstat(name)
		if e != nil || !file.Mode().IsRegular() || file.Mode().Perm() != 0600 || !trusted(file) || file.Sys().(*syscall.Stat_t).Nlink != 1 || time.Since(file.ModTime()) < 24*time.Hour {
			return false
		}
	}
	for _, name := range names {
		if stage.Remove(name) != nil {
			return false
		}
	}
	return true
}
