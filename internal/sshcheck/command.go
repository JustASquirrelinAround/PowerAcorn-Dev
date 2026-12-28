package sshcheck

import (
	"bytes"
	"io"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Only a small set of local results crosses IPC. Device output can contain
// arbitrary terminal data and must never be displayed or logged.
type Permission string

const (
	Allowed        Permission = "allowed"
	Executable     Permission = "executable"
	Unconfirmed    Permission = "unconfirmed"
	NeedsPassword  Permission = "needs-password"
	SudoUnverified Permission = "sudo-unverified"
)

// Both cmd.exe and PowerShell accept these literal, read-only queries.
// Filter on the invariant privilege name, not a localized description.
// A disabled privilege can still be enabled by shutdown.exe.
const windowsPath = "where.exe shutdown.exe"
const windowsPrivilege = "whoami.exe /priv /fo csv /nh | findstr.exe /i SeShutdownPrivilege"

const sudoPrompt = "PowerAcornPasswordRequest"

var plainCommand = regexp.MustCompile(`^[a-zA-Z0-9_/][a-zA-Z0-9_./-]*( [a-zA-Z0-9_./-]+)*$`)

func ValidCommand(command string) bool {
	if len(command) > 256 || !plainCommand.MatchString(command) {
		return false
	}
	if usesPassword(command) {
		_, ok := SudoTarget(command)
		return ok
	}
	return true
}

func usesPassword(command string) bool {
	return strings.HasPrefix(strings.TrimPrefix(command, "/usr/bin/"), "sudo -S ")
}

// Answer exactly one sudo prompt on SSH stdin. A NOPASSWD command must
// never inherit the saved password as its input.
type responder struct {
	input    io.WriteCloser
	password []byte
	seen     []byte
}

func (r *responder) Write(p []byte) (int, error) {
	if r.password != nil {
		r.seen = append(r.seen, p...)
		if bytes.Contains(r.seen, []byte(sudoPrompt)) {
			defer r.input.Close()
			password := r.password
			r.password = nil
			if _, err := r.input.Write(password); err != nil {
				return 0, err
			}
			if _, err := r.input.Write([]byte{'\n'}); err != nil {
				return 0, err
			}
		} else if len(r.seen) > len(sudoPrompt) {
			r.seen = bytes.Clone(r.seen[len(r.seen)-len(sudoPrompt):])
		}
	}
	return len(p), nil
}

// PrepareCommand handles stdin only for an explicit sudo -S invocation.
// The password is never interpolated into command text.
func PrepareCommand(s *ssh.Session, command string, password []byte) (string, error) {
	if !usesPassword(command) {
		return command, nil
	}
	input, err := s.StdinPipe()
	if err != nil {
		return "", err
	}
	s.Stderr = &responder{input: input, password: password}
	return strings.Replace(command, "sudo -S ", "sudo -S -p "+sudoPrompt+" ", 1), nil
}

func probeCommand(client *ssh.Client, command string, password []byte) (string, bool) {
	s, err := client.NewSession()
	if err != nil {
		return "", false
	}
	defer s.Close()
	cmd, err := PrepareCommand(s, command, password)
	if err != nil {
		return "", false
	}
	var output probeOutput
	s.Stdout = &output
	if s.Run(cmd) != nil || output.overflow {
		return "", false
	}
	return strings.TrimSpace(output.buffer.String()), true
}

func inspectCommand(client *ssh.Client, command string, password []byte) Permission {
	if !ValidCommand(command) {
		return Unconfirmed
	}
	if target, ok := SudoTarget(command); ok {
		sudo, _, _ := strings.Cut(command, " ")
		flag := " -n"
		if usesPassword(command) {
			flag = " -S"
		}
		// -k ignores cached credentials. -l only queries policy for the
		// exact command, including arguments. It cannot execute the target.
		listed, ok := probeCommand(client, sudo+flag+" -k -l -- "+string(target), password)
		if !ok || listed != string(target) {
			return SudoUnverified
		}
		if usesPassword(command) {
			return Allowed
		}
		// Permission to list a command alone does not imply NOPASSWD.
		rules, ok := probeCommand(client, sudo+" -n -k -l", nil)
		if !ok {
			return SudoUnverified
		}
		return passwordless(rules, string(target))
	}
	binary, _, _ := strings.Cut(command, " ")
	if strings.EqualFold(binary, "shutdown.exe") || strings.EqualFold(binary, "shutdown") && strings.Contains(strings.ToLower(command), " /s") {
		path, found := probeCommand(client, windowsPath, nil)
		if !found || !strings.HasSuffix(strings.ToLower(strings.TrimSpace(path)), `\system32\shutdown.exe`) {
			return Unconfirmed
		}
		output, found := probeCommand(client, windowsPrivilege, nil)
		if found && strings.HasPrefix(strings.ToLower(output), `"seshutdownprivilege",`) && (strings.EqualFold(command, "shutdown.exe /s /t 0") || strings.EqualFold(command, "shutdown.exe /s /f /t 0")) {
			return Allowed
		}
		return Unconfirmed
	}
	if binary == "sudo" || binary == "/usr/bin/sudo" {
		return SudoUnverified
	}
	check := "command -v " + binary + " >/dev/null"
	if strings.Contains(binary, "/") {
		check = "test -f " + binary + " && test -x " + binary
	}
	uid, ok := probeCommand(client, check+" && id -u", nil)
	if !ok {
		return Unconfirmed
	}
	if uid == "0" {
		return Allowed
	}
	return Executable
}

// Recognize common unambiguous root rules. Do not guess about aliases,
// negations, wildcards or a multiple-command rule.
func passwordless(list, target string) Permission {
	result := SudoUnverified
	for _, line := range strings.Split(list, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "(") {
			continue
		}
		runAs, rule, found := strings.Cut(line, ")")
		if !found {
			return SudoUnverified
		}
		user, _, _ := strings.Cut(runAs[1:], ":")
		if strings.TrimSpace(user) != "root" && strings.TrimSpace(user) != "ALL" {
			continue
		}
		rule, noPassword := strings.CutPrefix(strings.TrimSpace(rule), "NOPASSWD:")
		rule = strings.TrimSpace(strings.TrimPrefix(rule, "PASSWD:"))
		if strings.ContainsAny(rule, ",!*?[]") {
			return SudoUnverified
		}
		if rule == "ALL" || rule == target || (!strings.Contains(rule, " ") && strings.HasPrefix(target, rule+" ")) {
			result = NeedsPassword
			if noPassword {
				result = Allowed
			}
		}
	}
	return result
}
