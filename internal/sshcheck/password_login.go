package sshcheck

import (
	"context"
	"errors"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Report only fixed local outcomes. Never forward banners, prompts, method
// lists or error strings from the SSH peer to the browser or audit log.
const (
	PasswordNotOffered  Result = "password-not-offered"
	KeyOnly             Result = "public-key-only"
	FurtherAuth         Result = "additional-auth-required"
	UnsupportedPrompt   Result = "unsupported-prompt"
	PasswordInterrupted Result = "password-interrupted"
	HandshakeFailed     Result = "handshake-failed"
	AuthTimeout         Result = "authentication-timeout"
)

var stopLogin = errors.New("end single SSH login test")

// PasswordAuth shares one login policy between Test connection and real
// shutdown. The client must have used the credential, even on a server
// which accepts "none".
func PasswordAuth(password []byte) (ssh.ClientAuthCallback, *bool, func(Result) KeyReply) {
	used, selected, interactive := false, false, false
	outcome := AuthUnconfirmed
	choose := func(auth *ssh.ClientAuthContext) (ssh.AuthMethod, error) {
		if selected {
			if used && len(auth.PartialSuccessMethods) > 0 {
				outcome = FurtherAuth
			}
			return nil, stopLogin
		}
		selected = true
		methods := auth.AllowedMethods
		// Choose once, before supplying credentials. Never switch methods
		// after rejection or partial success.
		switch {
		case slices.Contains(methods, "password"):
			return ssh.PasswordCallback(func() (string, error) {
				used = true
				return string(password), nil
			}), nil
		case slices.Contains(methods, "keyboard-interactive"):
			interactive = true
			return ssh.KeyboardInteractive(func(_, instruction string, questions []string, echo []bool) ([]string, error) {
				// RFC 4256 servers may finish with an informational message.
				// Acknowledge it with zero answers. Never echo its text.
				if used && len(questions) == 0 && len(echo) == 0 {
					return nil, nil
				}
				// Never answer a second challenge, echoing prompt, OTP or arbitrary text.
				if used || strings.TrimSpace(instruction) != "" || len(questions) != 1 || len(echo) != 1 || echo[0] ||
					!strings.EqualFold(strings.TrimSpace(questions[0]), "password:") {
					outcome = UnsupportedPrompt
					return nil, stopLogin
				}
				used = true
				return []string{string(password)}, nil
			}), nil
		case len(methods) == 1 && methods[0] == "publickey":
			outcome = KeyOnly
		case len(methods) > 0:
			outcome = PasswordNotOffered
		}
		return nil, stopLogin
	}
	return choose, &used, func(result Result) KeyReply {
		if result == AuthUnconfirmed {
			result = outcome
			if used && outcome == AuthUnconfirmed {
				result = PasswordInterrupted
			}
		}
		return KeyReply{Result: result, KeyboardInteractive: interactive && result == Authenticated}
	}
}
func passwordLogin(ctx context.Context, account Account, password []byte) KeyReply {
	return checkLoginCommand(ctx, account, password, "")
}

func checkLoginCommand(ctx context.Context, account Account, password []byte, command string) KeyReply {
	choose, used, report := PasswordAuth(password)
	login := loginMethod{callback: choose, used: used}
	var permission Permission
	if command != "" {
		login.inspect = func(client *ssh.Client) { permission = inspectCommand(client, command, password) }
	}
	reply := report(handshake(ctx, account.Target, account.User, login, ""))
	reply.Permission = permission
	return reply
}
