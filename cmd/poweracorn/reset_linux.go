package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"

	"golang.org/x/term"
	"poweracorn/internal/web"
)

func resetPassword(ctx context.Context) error {
	if os.Getuid() != 0 || os.Geteuid() != 0 {
		return errors.New("password recovery requires a root terminal. Use sudo poweracorn reset-password")
	}
	webUID, err := uid("poweracorn-web")
	if err != nil || webUID == 0 {
		return errors.New("check the installed PowerAcorn web account")
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return errors.New("open an interactive terminal on the PowerAcorn host")
	}
	defer tty.Close()
	fd := int(tty.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return errors.New("cannot read terminal settings")
	}
	defer term.Restore(fd, state)
	fmt.Fprintln(tty, "Reset the PowerAcorn administrator password. This signs out all browsers.")
	read := func(prompt string) ([]byte, error) {
		fmt.Fprint(tty, prompt)
		// A terminal read can wait past SIGINT. Restore echo before returning on cancellation.
		type result struct {
			value []byte
			err   error
		}
		done := make(chan result, 1)
		go func() { v, err := term.ReadPassword(fd); done <- result{v, err} }()
		defer fmt.Fprintln(tty)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case r := <-done:
			return r.value, r.err
		}
	}
	if err = confirmReset(read, func(password string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return web.RequestPasswordReset(ctx, webUID, password)
	}); err != nil {
		return err
	}
	fmt.Fprintln(tty, "Administrator password reset. Sign in again with the new password.")
	return nil
}

func confirmReset(read func(string) ([]byte, error), save func(string) error) error {
	next, err := read("New password (12 to 256 bytes) ")
	if err != nil {
		return err
	}
	defer clear(next)
	confirm, err := read("Confirm new password ")
	if err != nil {
		return err
	}
	defer clear(confirm)
	if !bytes.Equal(next, confirm) {
		return errors.New("passwords do not match. No change made")
	}
	return save(string(next))
}
