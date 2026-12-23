package sshcheck

import (
	"bytes"
	"errors"
	"path"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh"
)

const sudoList = "/usr/bin/sudo -n -l -- "
const safeSessionRequest = "/bin/false"

const (
	SudoListed      Result = "sudo-policy-listed"
	SudoUnconfirmed Result = "sudo-policy-unconfirmed"
)

var sudoDraft = regexp.MustCompile(`^(?:/usr/bin/)?sudo -[nS] (?:-- )?(/[a-zA-Z0-9_./-]+(?: [a-zA-Z0-9_./-]+)*)$`)

type sudoTarget string

// SudoTarget extracts the exact absolute command and arguments that sudo may list.
func SudoTarget(draft string) (sudoTarget, bool) {
	if len(draft) > 256 {
		return "", false
	}
	match := sudoDraft.FindStringSubmatch(draft)
	if len(match) == 0 {
		return "", false
	}
	command, _, _ := strings.Cut(match[1], " ")
	if command == "/" || path.Clean(command) != command {
		return "", false
	}
	return sudoTarget(match[1]), true
}

func (target sudoTarget) Entry(publicKey string) string {
	return `restrict,command="` + sudoList + string(target) + `" ` + publicKey
}

type probeOutput struct {
	buffer   bytes.Buffer
	overflow bool
}

func (output *probeOutput) Write(data []byte) (int, error) {
	if output.buffer.Len()+len(data) > 1024 {
		output.overflow = true
		return 0, errors.New("SSH diagnostic output limit")
	}
	return output.buffer.Write(data)
}

// inspectSudo never transmits the saved command or a shell request. The device's
// purpose-specific, restricted key supplies the fixed sudo listing operation.
func inspectSudo(conn ssh.Conn, channels <-chan ssh.NewChannel, requests <-chan *ssh.Request, target sudoTarget) Result {
	client := ssh.NewClient(conn, channels, requests)
	session, err := client.NewSession()
	if err != nil {
		return SudoUnconfirmed
	}
	defer session.Close()

	var stdout, stderr probeOutput
	session.Stdout = &stdout
	session.Stderr = &stderr
	if err := session.Run(safeSessionRequest); err != nil || stdout.overflow || stderr.overflow ||
		strings.TrimSpace(stdout.buffer.String()) != string(target) {
		return SudoUnconfirmed
	}
	return SudoListed
}
