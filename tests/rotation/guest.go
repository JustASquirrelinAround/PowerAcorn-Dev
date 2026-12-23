//go:build rotationfixture

// Only built into the networkless, read-only test image by rotation.sh.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/relay"
	"poweracorn/internal/secret"
	"poweracorn/internal/sshcheck"
)

const state = "/var/lib/poweracorn-automation"
const keys = "/etc/poweracorn-credentials/"

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	self, err := os.Stat("/proc/self/exe")
	must(err)
	stub, err := os.Stat("/usr/bin/systemctl")
	must(err)
	if !os.SameFile(self, stub) {
		panic("fixture only")
	}
	if os.Args[0] == "/usr/bin/systemctl" {
		if strings.Join(os.Args[1:], " ") != "show --property=ActiveState --value poweracorn-automation.service" {
			panic("unexpected service command")
		}
		fmt.Println("inactive")
		return
	}
	syscall.Umask(0077)
	if os.Getuid() == 4101 {
		checkStore(os.Args[1] == "create")
		return
	}
	run := func(action string) {
		cmd := exec.Command("/fixture", action)
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 4101, Gid: 4103}}
		cmd.Stderr = os.Stderr
		must(cmd.Run())
	}
	for _, purpose := range []string{"ssh", "smtp"} {
		key := make([]byte, 32)
		rand.Read(key)
		path := keys + purpose + "-master.key"
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		must(err)
		_, err = f.Write(key)
		must(err)
		must(f.Chown(0, 4103))
		must(f.Chmod(0640))
		must(f.Close())
	}
	run("create")
	for _, purpose := range []string{"ssh", "smtp"} {
		path := keys + purpose + "-master.key"
		before, err := secret.ReadMaster(path, 0)
		must(err)
		cmd := exec.Command("/poweracorn", "rotate-key", purpose)
		cmd.Stderr = os.Stderr
		must(cmd.Run())
		after, err := secret.ReadMaster(path, 0)
		must(err)
		if bytes.Equal(before, after) {
			panic("unchanged key")
		}
		run("check")
	}
	fmt.Println("SSH and SMTP rotation passed with separate root and automation accounts")
}

func checkStore(create bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	action := sshcheck.KeyStatus
	if create {
		action = sshcheck.KeyCreate
	}
	vault := sshcheck.OpenVault(state)
	req := sshcheck.KeyRequest{Account: sshcheck.Account{Target: sshcheck.Target{Endpoint: "192.168.1.8:22", Fingerprint: "SHA256:" + strings.Repeat("A", 43)}, User: "ups"}, Action: action}
	reply := vault.Handle(ctx, req)
	if reply.Result != sshcheck.KeyReady {
		panic("could not read SSH key")
	}
	if create {
		must(os.WriteFile(state+"/fingerprint", []byte(reply.Fingerprint), 0600))
	}
	pin, err := os.ReadFile(state + "/fingerprint")
	must(err)
	if string(pin) != reply.Fingerprint {
		panic("SSH identity changed")
	}
	master, err := secret.ReadMaster(keys+"smtp-master.key", 0)
	must(err)
	seal, err := secret.Cipher(master)
	must(err)
	j := history.Journal{Seal: seal}
	done := make(chan struct{})
	go func() { defer close(done); j.Run(ctx, state+"/history.db") }()
	for j.Status() != history.Recording && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
	must(ctx.Err())
	email := history.MailRequest{Action: "status"}
	if create {
		email = history.MailRequest{Action: "save", Revision: "new", Credentials: &relay.Credentials{},
			Route: &history.Route{Endpoint: relay.Endpoint{Host: "smtp.example.org", Port: 587, TLS: "starttls", From: "a@example.org", To: "b@example.org"}, Events: []string{history.OnBattery}, Devices: []string{}}}
	}
	result, err := j.Mail(ctx, email)
	must(err)
	if result.Route == nil || result.Route.Endpoint.Host != "smtp.example.org" {
		panic("could not read SMTP profile")
	}
	cancel()
	<-done
}
