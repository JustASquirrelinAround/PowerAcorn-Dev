package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"poweracorn/internal/buildinfo"
	"poweracorn/internal/history"
	"poweracorn/internal/ipc"
	devices "poweracorn/internal/live"
	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
	"poweracorn/internal/relay"
	"poweracorn/internal/secret"
	"poweracorn/internal/setup"
	"poweracorn/internal/sshcheck"
	"poweracorn/internal/web"
)

const webStateDir = "/var/lib/poweracorn-web"

func uid(name string) (uint32, error) {
	u, err := user.Lookup(name)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(u.Uid, 10, 32)
	return uint32(n), err
}

func peer(role, other string) (uint32, error) {
	self, err := uid("poweracorn-" + role)
	if err != nil {
		return 0, err
	}
	remote, err := uid("poweracorn-" + other)
	if err != nil {
		return 0, err
	}
	if int(self) != os.Geteuid() || remote == self || remote == 0 {
		return 0, errors.New("distinct service accounts required")
	}
	return remote, nil
}

func poll(ctx context.Context, m *monitor.Monitor, observe func(monitor.Snapshot)) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		_ = m.Poll(ctx)
		if observe != nil && ctx.Err() == nil {
			observe(m.Snapshot())
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func dashboard(ctx context.Context, installed bool, read func(context.Context) (monitor.Snapshot, error), recent func(context.Context) ([]history.Event, error), samples history.SampleReader, health func(context.Context) (string, error), sshAccess web.SSHAccess, mail web.MailService, deviceControl protection.Service) error {
	var cert tls.Certificate
	var fingerprint string
	var handler *web.Server
	var file string
	var err error
	if installed {
		handler, cert, fingerprint, err = web.Installed("/etc/poweracorn", webStateDir, read, recent, health, sshAccess)
		if err != nil {
			return err
		}
	} else {
		cert, fingerprint, err = web.Identity()
		if err != nil {
			return err
		}
		var code string
		handler, code = web.New(read)
		dir, err := os.MkdirTemp("", "poweracorn-login-")
		if err != nil {
			return err
		}
		defer os.Remove(dir)
		file = filepath.Join(dir, "access-code")
		defer os.Remove(file)
		if err := os.WriteFile(file, []byte(code+"\n"), 0600); err != nil {
			return err
		}
	}

	network, listenAddress := "tcp4", "127.0.0.1:8443"
	if installed {
		listenAddress = "0.0.0.0:" + web.InstalledHTTPSPort
		if os.Getenv("POWERACORN_HTTPS_IPV6") == "1" {
			network, listenAddress = "tcp", ":"+web.InstalledHTTPSPort
		}
	}
	listener, err := net.Listen(network, listenAddress)
	if err != nil {
		return err
	}
	defer listener.Close()
	if installed {
		go handler.RunUpdateChecks(ctx)
	}
	srv := web.DashboardServer(handler)
	srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
	if installed {
		handler.Mail = mail
		go handler.RunReminders(ctx)
		handler.DeviceControl = deviceControl
		go handler.SyncNetworkRoles(ctx)
		handler.Samples = samples
		go func() {
			if err := ipc.ServeRecovery(ctx, handler.ResetAdministrator); err != nil {
				log.Print("local password recovery unavailable. Check the web runtime directory")
			}
		}()
		srv.TLSConfig = handler.RenewableTLS(ctx, "/etc/poweracorn", cert)
	}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	if installed {
		fmt.Printf("Dashboard listening on %s\nCertificate SHA-256 %s\n", listenAddress, fingerprint)
		defer handler.StartHTTPMonitor(ctx, os.Getenv("POWERACORN_HTTP_MONITOR"))()
	} else {
		fmt.Printf("Open https://localhost:8443/\nCertificate SHA-256 %s\n", fingerprint)
	}
	if file != "" {
		fmt.Printf("One-time access code file %s\n", file)
	}
	err = srv.ServeTLS(listener, "", "")
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func serveAutomation(ctx context.Context, webUID uint32, m *monitor.Monitor, live bool) error {
	if live {
		lock, lockErr := lockCredentials(keyDirectory, false)
		if lockErr == nil {
			defer lock.Close()
		} else if !os.IsNotExist(lockErr) && !os.IsPermission(lockErr) {
			return lockErr
		}
	}
	pollContext, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	var observe func(monitor.Snapshot)
	var journal history.Journal
	var vault *sshcheck.Vault
	var control protection.Service
	var keys func(context.Context, sshcheck.KeyRequest) sshcheck.KeyReply
	if live {
		for _, purpose := range []string{"ssh", "smtp"} {
			if secret.RotationPending(filepath.Join(keyDirectory, masterName(purpose))) {
				log.Printf("Pending %s key rotation. Finish with poweracorn rotate-key %s during maintenance.", purpose, purpose)
			}
		}
		config, err := relay.New(os.Getenv("POWERACORN_MAIL_FROM"), os.Getenv("POWERACORN_MAIL_TO"), os.Getenv("POWERACORN_MAIL_TLS_NAME"))
		if err != nil {
			journal.InvalidMail = true
			log.Print("invalid local relay settings, email disabled")
		}
		journal.Relay = config
		key, keyErr := secret.ActiveMaster("/etc/poweracorn-credentials/smtp-master.key", 0)
		mailUID, peerErr := peer("automation", "mail")
		if keyErr == nil && peerErr == nil && mailUID != webUID && config.Binding() == "" && !journal.InvalidMail {
			journal.Seal, _ = secret.Cipher(key)
			journal.Submit = func(ctx context.Context, s relay.Submission) string { return ipc.SubmitSMTP(ctx, mailUID, s) }
		}
		clear(key)
		if journal.Seal == nil && config.Binding() == "" {
			journal.InvalidMail = true
			log.Print("SMTP settings unavailable. Check the mail account and master key.")
		}
		observe = automationObserver(pollContext, &journal)
		historyDone := make(chan struct{})
		go func() {
			defer close(historyDone)
			journal.Run(pollContext, "/var/lib/poweracorn-automation/history.db")
		}()
		defer func() { <-historyDone }()
		vault = sshcheck.OpenVault("/var/lib/poweracorn-automation")
		var detach func()
		control, keys, detach = devices.Attach(pollContext, m, vault, &journal, ipc.RequestReturn)
		defer detach()
	}
	go func() {
		defer close(done)
		poll(pollContext, m, observe)
	}()
	defer func() { stop(); <-done }()
	if !live {
		return ipc.Serve(ctx, ipc.Socket, webUID, m.Snapshot, nil, nil, nil, nil, nil, nil, nil)
	}
	return ipc.Serve(ctx, ipc.Socket, webUID, m.Snapshot, journal.Recent, journal.Samples, journal.Status, journal.Mail, sshcheck.Check, keys, control)
}

func configureWebCertificate() error {
	interfaces, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	stable, err := certificateIPv6()
	if err != nil {
		return err
	}
	var hosts, ipv6 []string
	for _, address := range interfaces {
		ip, _, err := net.ParseCIDR(address.String())
		if err == nil && ip.IsGlobalUnicast() {
			if ip.To4() != nil {
				hosts = append(hosts, ip.String())
			} else if stable[ip.String()] {
				ipv6 = append(ipv6, ip.String())
			}
		}
	}
	slices.Sort(hosts)
	hosts = slices.Compact(hosts)
	if len(hosts) == 0 {
		return errors.New("no network IPv4 address found. Connect the host to the network and rerun the installer")
	}
	addresses := []net.IP{net.IPv4(127, 0, 0, 1)}
	slices.Sort(ipv6)
	for _, host := range append(slices.Clone(hosts), slices.Compact(ipv6)...) {
		addresses = append(addresses, net.ParseIP(host))
	}
	if _, err := web.ConfigureWebCertificate("/etc/poweracorn", addresses); err != nil {
		return err
	}
	for _, host := range hosts {
		fmt.Println(host)
	}
	return nil
}

func installerPassword(input io.Reader) (string, error) {
	line, err := bufio.NewReader(io.LimitReader(input, 257)).ReadString('\n')
	if err != nil {
		if len(line) > 256 {
			return "", errors.New("password must contain 12 to 256 bytes and at least one non-space character")
		}
		return "", errors.New("expected a password from the installer")
	}
	return strings.TrimSuffix(line, "\n"), nil
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: poweracorn -up|version|demo|automation|web|reset-password|rotate-key|uninstall")
	}

	if args[0] == "-up" || args[0] == "update" {
		if len(args) != 1 {
			return errors.New("usage: poweracorn -up")
		}
		return updateInstalled(ctx)
	}
	if args[0] == "check-update-power" && len(args) == 1 {
		return checkUpdatePower(ctx)
	}
	if args[0] == "uninstall" {
		return uninstall(ctx, args)
	}
	if args[0] == "rotate-key" && len(args) == 2 {
		switch args[1] {
		case "ssh":
			return rotateKey(ctx, "ssh")
		case "smtp":
			return rotateKey(ctx, "smtp")
		default:
			return errors.New("choose ssh or smtp")
		}
	}
	if args[0] == "credential-worker" && len(args) == 3 {
		return rotationWorker(ctx, args[1], args[2])
	}
	if args[0] == "reset-password" {
		if len(args) != 1 {
			return errors.New("usage: poweracorn reset-password")
		}
		return resetPassword(ctx)
	}
	if args[0] == "version" || args[0] == "--version" {
		if len(args) != 1 {
			return errors.New("usage: poweracorn version")
		}
		info := buildinfo.Current()
		fmt.Printf("PowerAcorn %s (%s, %s)\n", info.Version, info.Architecture, info.Toolchain)
		if info.SHA256 != "" {
			fmt.Printf("Binary SHA-256 %s\n", info.SHA256)
		}
		return nil
	}
	if args[0] == "configure-web-certificate" {
		if os.Geteuid() != 0 || len(args) != 1 {
			return errors.New("certificate configuration requires root")
		}
		return configureWebCertificate()
	}
	if args[0] == "setup-helper" {
		if os.Geteuid() != 0 || len(args) != 1 {
			return errors.New("setup helper requires root")
		}
		webUID, err := uid("poweracorn-web")
		if err != nil {
			return err
		}
		if webUID == 0 {
			return errors.New("web account must be unprivileged")
		}
		automationUID, err := uid("poweracorn-automation")
		if err != nil {
			return err
		}
		return ipc.ServeSetup(ctx, webUID, automationUID, setup.Production())
	}
	if args[0] == "provision" {
		if os.Geteuid() != 0 || len(args) != 2 {
			return errors.New("provision requires root and a staging directory")
		}
		password, err := installerPassword(os.Stdin)
		if err != nil {
			return err
		}
		return web.Provision(args[1], password)
	}
	if os.Geteuid() == 0 {
		return errors.New("run as an unprivileged user")
	}
	mode := args[0]
	fs := flag.NewFlagSet(mode, flag.ContinueOnError)
	scenario := "online"
	live := false
	if mode == "automation" {
		fs.BoolVar(&live, "nut", false, "read local upsd")
	}
	if mode == "demo" || mode == "automation" {
		fs.StringVar(&scenario, "scenario", "online", "online or cycle")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || (scenario != "online" && scenario != "cycle") {
		return errors.New("invalid simulation arguments")
	}

	switch mode {
	case "mail":
		automationUID, err := peer(mode, "automation")
		if err != nil {
			return err
		}
		return ipc.ServeSMTP(ctx, automationUID)
	case "demo":
		sim := &monitor.Simulator{Scenario: scenario}
		m := monitor.New(monitor.Protocol{Connect: sim.Connect}, time.Now)
		go poll(ctx, m, nil)
		return dashboard(ctx, false, func(context.Context) (monitor.Snapshot, error) { return m.Snapshot(), nil }, nil, nil, nil, web.SSHAccess{}, nil, nil)
	case "automation":
		webUID, err := peer(mode, "web")
		if err != nil {
			return err
		}
		sim := &monitor.Simulator{Scenario: scenario}
		m := monitor.New(monitor.Protocol{Connect: sim.Connect}, time.Now)
		if live {
			m = monitor.NewNUT(time.Now)
			if err := m.WithRemote(os.Getenv("CREDENTIALS_DIRECTORY")); err != nil {
				log.Print("Remote NUT settings unavailable. Check the automation service credentials.")
			}
		}
		return serveAutomation(ctx, webUID, m, live)
	case "web":
		automationUID, err := peer(mode, "automation")
		if err != nil {
			return err
		}
		return dashboard(ctx, true,
			func(ctx context.Context) (monitor.Snapshot, error) { return ipc.Fetch(ctx, ipc.Socket, automationUID) },
			func(ctx context.Context) ([]history.Event, error) {
				return ipc.FetchHistory(ctx, ipc.Socket, automationUID)
			},
			func(ctx context.Context, q history.SampleQuery) (history.Samples, error) {
				return ipc.FetchSamples(ctx, ipc.Socket, automationUID, q)
			},
			func(ctx context.Context) (string, error) {
				return ipc.FetchHealth(ctx, ipc.Socket, automationUID)
			},
			web.SSHAccess{
				Check: func(ctx context.Context, target sshcheck.Target) (sshcheck.Result, error) {
					return ipc.CheckSSH(ctx, ipc.Socket, automationUID, target)
				},
				Key: func(ctx context.Context, request sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
					return ipc.SSHKey(ctx, ipc.Socket, automationUID, request)
				},
			},
			func(ctx context.Context, request history.MailRequest) (history.MailStatus, error) {
				return ipc.Mail(ctx, ipc.Socket, automationUID, request)
			},
			func(ctx context.Context, q protection.Request) (protection.Status, error) {
				return ipc.Protection(ctx, ipc.Socket, automationUID, q)
			},
		)
	default:
		return errors.New("unknown service mode")
	}
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
