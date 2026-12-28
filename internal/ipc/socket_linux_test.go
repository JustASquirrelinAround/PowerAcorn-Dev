package ipc

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
	"poweracorn/internal/sshcheck"
)

func start(t *testing.T, uid uint32, sample monitor.Snapshot, recent func(context.Context) ([]history.Event, error), probe func(context.Context, sshcheck.Target) sshcheck.Result, keys func(context.Context, sshcheck.KeyRequest) sshcheck.KeyReply) string {
	t.Helper()
	path := filepath.Join(shortSocketDir(t), "ipc")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, path, uid, func() monitor.Snapshot { return sample }, recent, func(ctx context.Context, q history.SampleQuery) (history.Samples, error) {
			return history.Samples{Device: q.Device}, nil
		}, func() string { return history.Recording }, func(_ context.Context, req history.MailRequest) (history.MailStatus, error) {
			s := history.MailStatus{State: "configured"}
			if req.Action == "test" {
				s.Test = "queued"
			}
			return s, nil
		}, probe, keys, func(ctx context.Context, q protection.Request) (protection.Status, error) {
			if q.Action == protection.TestShutdown {
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) < 12*time.Second {
					return protection.Status{}, context.DeadlineExceeded
				}
				return protection.Status{Test: &protection.TestResult{Kind: history.ShutdownUnknown, Detail: "test reply"}}, nil
			}
			return protection.Status{Devices: map[string]protection.DeviceState{"NAS": {Enabled: q.Action == protection.Devices}}}, nil

		})
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		info, err := os.Stat(path)
		if err == nil && info.Mode().Perm() == 0660 {
			return path
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("socket unavailable")
	return ""
}

func TestSocketContract(t *testing.T) {
	uid := uint32(os.Getuid())
	sample := monitor.Snapshot{Source: "simulation", Quality: "waiting"}
	path := start(t, uid, sample, nil, nil, nil)
	if s, err := Fetch(t.Context(), path, uid); err != nil || s.Source != "simulation" {
		t.Fatal(s, err)
	}
	if result, err := FetchSamples(t.Context(), path, uid, history.SampleQuery{Device: "rack", Days: 1}); err != nil || result.Device != "rack" {
		t.Fatal("samples unavailable")
	}
	for _, test := range []bool{false, true} {
		if status, err := Mail(t.Context(), path, uid, history.MailRequest{Action: map[bool]string{true: "test", false: "status"}[test]}); err != nil || status.State != "configured" || (status.Test == "queued") != test {
			t.Fatal(status, err)
		}
	}
	if _, err := Fetch(t.Context(), path, uid+1); err == nil {
		t.Fatal("accepted different server UID")
	}
	if _, err := Fetch(t.Context(), start(t, uid+1, sample, nil, nil, nil), uid); err == nil {
		t.Fatal("accepted different client UID")
	}
	conn, err := net.Dial("unixpacket", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err = conn.Write([]byte("snapshot.v1 extra")); err != nil {
		t.Fatal(err)
	}
	if n, _ := conn.Read(make([]byte, 16)); n != 0 {
		t.Fatal("unknown operation got a response")
	}
}

func TestSnapshotCarriesExtendedFleetReadings(t *testing.T) {
	sample := monitor.Snapshot{Source: "nut", Quality: "fresh"}
	reference := 1620
	for i := range 65 {
		sample.Devices = append(sample.Devices, monitor.Device{
			ID: fmt.Sprintf("ups-%02d", i), Remote: i == 64, RuntimeReference: &reference, State: "online", Flags: "OL",
			Readings: map[string]float64{"output.voltage": 230.9, "input.frequency": 50, "ups.realpower": 295, "battery.voltage": 26.8},
			Details:  map[string]string{"ups.model": strings.Repeat("&", 48), "ups.mfr": strings.Repeat("<", 48)},
		})
	}
	uid := uint32(os.Getuid())
	snapshot, err := Fetch(t.Context(), start(t, uid, sample, nil, nil, nil), uid)
	if err != nil || len(snapshot.Devices) != 65 || !snapshot.Devices[64].Remote ||
		snapshot.Devices[64].RuntimeReference == nil || *snapshot.Devices[64].RuntimeReference != reference || snapshot.Devices[64].Readings["ups.realpower"] != 295 {
		t.Fatalf("fleet readings unavailable: %d devices, %v", len(snapshot.Devices), err)
	}
}

func TestHistorySocket(t *testing.T) {
	uid := uint32(os.Getuid())
	recent := func(context.Context) ([]history.Event, error) {
		return []history.Event{{ID: 1, Device: "rack", Kind: history.OnBattery}}, nil
	}
	sample := monitor.Snapshot{Source: "nut", Quality: "offline"}
	path := start(t, uid, sample, recent, nil, nil)
	events, err := FetchHistory(t.Context(), path, uid)
	if err != nil || len(events) != 1 || events[0].Device != "rack" || events[0].Kind != history.OnBattery {
		t.Fatal(events, err)
	}
	if _, err := FetchHistory(t.Context(), path, uid+1); err == nil {
		t.Fatal("accepted a different server UID")
	}
	if _, err := FetchHistory(t.Context(), start(t, uid+1, sample, recent, nil, nil), uid); err == nil {
		t.Fatal("accepted a different client UID")
	}
	if _, err := FetchHistory(t.Context(), start(t, uid, sample, nil, nil, nil), uid); err == nil {
		t.Fatal("reported an unavailable journal as an empty journal")
	}
}

func TestHistoryCarriesFullJournalWithOutageEvidence(t *testing.T) {
	at := time.Date(2026, time.December, 13, 0, 0, 0, 999000000, time.UTC)
	charge, runtime := 100, 1<<31-1
	entries := make([]history.Event, history.Limit)
	for i := range entries {
		entries[i] = history.Event{
			ID: 1<<63 - 1 - int64(i), At: at, BeforeGap: at.Add(-time.Minute),
			Device: strings.Repeat("x", 64), Kind: history.UtilityRestored,
			Charge: &charge, Runtime: &runtime,
			Outage: history.OutageObservation{
				ID: strings.Repeat("A", 26), Interrupted: true, MinCharge: &charge, MinRuntime: &runtime,
			},
		}
	}
	for range 64 {
		entries = append(entries, history.Event{ID: 1 << 62, At: at, Device: strings.Repeat("x", 64), Kind: "rehearsal_power_on_complete"})
	}
	uid := uint32(os.Getuid())
	path := start(t, uid, monitor.Snapshot{}, func(context.Context) ([]history.Event, error) { return entries, nil }, nil, nil)
	result, err := FetchHistory(t.Context(), path, uid)
	if err != nil || len(result) != len(entries) || !result[0].BeforeGap.Equal(entries[0].BeforeGap) ||
		result[0].Outage.ID != entries[0].Outage.ID {
		t.Fatalf("got %d events, %v", len(result), err)
	}
}

func TestSSHQueryIsPeerCheckedAndKeepsTelemetryAvailable(t *testing.T) {
	uid := uint32(os.Getuid())
	sample := monitor.Snapshot{Source: "nut", Quality: "waiting"}
	target := sshcheck.Target{Endpoint: "192.168.1.50:22", Fingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}
	received := make(chan sshcheck.Target, 1)
	unblock := make(chan struct{})
	probe := func(ctx context.Context, value sshcheck.Target) sshcheck.Result {
		received <- value
		select {
		case <-ctx.Done():
			return sshcheck.Unavailable
		case <-unblock:
			return sshcheck.Verified
		}
	}
	if _, err := CheckSSH(t.Context(), start(t, uid, sample, nil, nil, nil), uid, target); err == nil {
		t.Fatal("monitor-only service accepted an SSH check")
	}
	if _, err := CheckSSH(t.Context(), start(t, uid+1, sample, nil, probe, nil), uid, target); err == nil {
		t.Fatal("SSH check accepted the wrong caller UID")
	}
	keys := func(_ context.Context, request sshcheck.KeyRequest) sshcheck.KeyReply {
		if request.Action != sshcheck.KeyStatus {
			t.Error("unexpected key mutation")
		}
		return sshcheck.KeyReply{Result: sshcheck.KeyMissing}
	}
	path := start(t, uid, sample, nil, probe, keys)
	finished := make(chan sshcheck.Result, 1)
	go func() {
		result, err := CheckSSH(t.Context(), path, uid, target)
		if err != nil {
			t.Error(err)
		}
		finished <- result
	}()
	select {
	case got := <-received:
		if got != target {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("automation never received the probe request")
	}
	if snapshot, err := Fetch(t.Context(), path, uid); err != nil || snapshot.Source != "nut" {
		t.Fatal("monitoring blocked by SSH check", snapshot, err)
	}
	if result, err := CheckSSH(t.Context(), path, uid, target); err != nil || result != sshcheck.Busy {
		t.Fatal("second check was not refused", result, err)
	}
	request := sshcheck.KeyRequest{Account: sshcheck.Account{Target: target, User: "upsops"}, Action: sshcheck.KeyStatus}
	if result, err := SSHKey(t.Context(), path, uid, request); err != nil || result.Result != sshcheck.KeyMissing {
		t.Fatal("read-only key lookup blocked by network check", result, err)
	}
	request.Action = sshcheck.KeyCreate
	if result, err := SSHKey(t.Context(), path, uid, request); err != nil || result.Result != sshcheck.Busy {
		t.Fatal("key mutation allowed during network check", result, err)
	}
	close(unblock)
	if result := <-finished; result != sshcheck.Verified {
		t.Fatal(result)
	}
}

func TestSSHKeyQueryUsesOnlyTypedAccountData(t *testing.T) {
	uid := uint32(os.Getuid())
	account := sshcheck.Account{
		Target: sshcheck.Target{Endpoint: "192.168.1.50:22", Fingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		User:   strings.Repeat("a", 64),
	}
	request := sshcheck.KeyRequest{Account: account, Action: sshcheck.KeyAuthenticate, Expected: account.Fingerprint,
		Purpose: sshcheck.SudoKeyPurpose, Draft: "sudo -n /" + strings.Repeat("x", 247)}
	received := make(chan sshcheck.KeyRequest, 1)
	keys := func(_ context.Context, request sshcheck.KeyRequest) sshcheck.KeyReply {
		received <- request
		return sshcheck.KeyReply{Result: sshcheck.SudoListed}
	}
	path := start(t, uid, monitor.Snapshot{}, nil, nil, keys)
	reply, err := SSHKey(t.Context(), path, uid, request)
	if err != nil || reply.Result != sshcheck.SudoListed || !reflect.DeepEqual(<-received, request) {
		t.Fatalf("key lookup returned %+v, %v", reply, err)
	}
	notAllowed := request
	notAllowed.Action = "exec"
	if _, err := SSHKey(t.Context(), path, uid, notAllowed); err == nil {
		t.Fatal("accepted an executable operation")
	}
	if _, err := SSHKey(t.Context(), path, uid+1, request); err == nil {
		t.Fatal("accepted an unexpected automation UID")
	}
	if _, err := SSHKey(t.Context(), start(t, uid, monitor.Snapshot{}, nil, nil, nil), uid, request); err == nil {
		t.Fatal("accepted a key query with the key service disabled")
	}
}

func TestHealthQueryChecksPeerAndReportsHistory(t *testing.T) {
	uid := uint32(os.Getuid())
	path := start(t, uid, monitor.Snapshot{}, nil, nil, nil)
	if got, err := FetchHealth(t.Context(), path, uid); err != nil || got != history.Recording {
		t.Fatal(got, err)
	}
	if _, err := FetchHealth(t.Context(), path, uid+1); err == nil {
		t.Fatal("accepted an unexpected automation UID")
	}
}

func TestPasswordLoginReturnsNegotiatedMethod(t *testing.T) {
	uid := uint32(os.Getuid())
	r := sshcheck.KeyRequest{
		Account: sshcheck.Account{Target: sshcheck.Target{Endpoint: "192.168.1.20:22", Fingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}, User: "backup"},
		Action:  sshcheck.KeyAuthenticate, Purpose: sshcheck.PasswordPurpose, Expected: strings.Repeat("b", 32),
	}
	path := start(t, uid, monitor.Snapshot{}, nil, nil, func(_ context.Context, req sshcheck.KeyRequest) sshcheck.KeyReply {
		if !reflect.DeepEqual(req, r) {
			t.Error("unexpected prompt test fields")
		}
		return sshcheck.KeyReply{Result: sshcheck.Authenticated, KeyboardInteractive: true}
	})
	if reply, err := SSHKey(t.Context(), path, uid, r); err != nil || reply.Result != sshcheck.Authenticated || !reply.KeyboardInteractive {
		t.Fatal("prompt test IPC failed", err)
	}
}

func TestPasswordMessageFitsPeerCheckedSocket(t *testing.T) {
	uid := uint32(os.Getuid())
	r := sshcheck.KeyRequest{
		Account: sshcheck.Account{Target: sshcheck.Target{Endpoint: "[fd12:1234:5678:9abc:def0:1234:5678:9abc]:65535", Fingerprint: "SHA256:" + strings.Repeat("A", 43)}, User: strings.Repeat("a", 64)},
		Action:  sshcheck.KeyCreate, Purpose: sshcheck.PasswordPurpose, Expected: strings.Repeat("b", 32), Secret: []byte(strings.Repeat("&", 256)),
	}
	keys := func(_ context.Context, req sshcheck.KeyRequest) sshcheck.KeyReply {
		if !reflect.DeepEqual(req, r) {
			t.Error("unexpected credential fields")
		}
		return sshcheck.KeyReply{Result: sshcheck.PasswordReady, Revision: strings.Repeat("a", 32)}
	}
	path := start(t, uid, monitor.Snapshot{}, nil, nil, keys)
	if _, err := SSHKey(t.Context(), path, uid+1, r); err == nil {
		t.Fatal("sent secret to untrusted peer")
	}
	if reply, err := SSHKey(t.Context(), path, uid, r); err != nil || !reply.Valid() || reply.Result != sshcheck.PasswordReady {
		t.Fatal("password IPC failed", err)
	}
	review := r
	review.Action, review.Expected, review.Draft = sshcheck.TestPermission, "", strings.Repeat("a", 256)
	path = start(t, uid, monitor.Snapshot{}, nil, nil, func(_ context.Context, req sshcheck.KeyRequest) sshcheck.KeyReply {
		if !reflect.DeepEqual(req, review) {
			t.Error("truncated permission review")
		}
		return sshcheck.KeyReply{Result: sshcheck.Authenticated, Permission: sshcheck.Unconfirmed}
	})
	if reply, err := SSHKey(t.Context(), path, uid, review); err != nil || !reply.Valid() || reply.Permission != sshcheck.Unconfirmed {
		t.Fatal("permission review IPC failed", err)
	}
}

func shortSocketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "pa-ipc-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

func TestShutdownSocket(t *testing.T) {
	uid := uint32(os.Getuid())
	path := start(t, uid, monitor.Snapshot{}, nil, nil, nil)
	state, err := Protection(t.Context(), path, uid, protection.Request{Action: protection.Devices})
	if err != nil || !state.Devices["NAS"].Enabled {
		t.Fatal(state, err)
	}
	for _, q := range []protection.Request{
		{Action: protection.TurnOn}, {Action: protection.TurnOff}, {Action: "start-test"}, {Action: protection.Devices, Names: []string{"NAS"}},
	} {
		if _, err := Protection(t.Context(), path, uid, q); err == nil {
			t.Fatal(q)
		}
	}
	manual := protection.Request{Action: protection.TestShutdown, Device: &protection.DevicePlan{
		Name: "NAS", UPS: "rack", Command: "/sbin/poweroff", Threshold: protection.Threshold{Trigger: "charge", Limit: 35},
		Account: sshcheck.Account{User: "ups", Target: sshcheck.Target{Endpoint: "192.168.1.2:22", Fingerprint: "SHA256:" + strings.Repeat("A", 43)}},
	}}
	if got, err := Protection(t.Context(), path, uid, manual); err != nil || got.Test == nil || got.Test.Kind != history.ShutdownUnknown {
		t.Fatal("manual result", got, err)
	}
	if _, err := Protection(t.Context(), path, uid+1, manual); err == nil {
		t.Fatal("accepted wrong peer")
	}
	q := protection.Request{Action: protection.TurnOff, Names: []string{"NAS"}}
	if got, err := Protection(t.Context(), path, uid, q); err != nil || got.Devices["NAS"].Enabled {
		t.Fatal(got, err)
	}
	if _, err := Protection(t.Context(), path, uid+1, q); err == nil {
		t.Fatal("accepted wrong peer")
	}
	if _, err := Protection(t.Context(), path, uid, protection.Request{Action: "arm"}); err == nil {
		t.Fatal("accepted invalid action")
	}
	var reply protection.Status
	if err := fetch(t.Context(), path, uid, protectionQuery+`{"action":"device-status","command":"test"}`, time.Second, &reply); err == nil {
		t.Fatal("accepted unknown fields")
	}
}

func TestUpdatePowerPeer(t *testing.T) {
	uid := uint32(os.Getuid())
	sample := monitor.Snapshot{Source: "nut", Quality: "fresh"}
	path := start(t, uid, sample, nil, nil, nil)
	if s, err := UpdatePower(t.Context(), path, uid); err != nil || s.Source != "nut" {
		t.Fatal(s, err)
	}
	if _, err := UpdatePower(t.Context(), path, uid+1); err == nil {
		t.Fatal("ignored automation uid")
	}
	other := start(t, uid+1, sample, nil, nil, nil)
	if _, err := UpdatePower(t.Context(), other, uid); (err == nil) != (uid == 0) {
		t.Fatal("expected only root preflight for non-web peer", err)
	}
	if _, err := Fetch(t.Context(), other, uid); err == nil {
		t.Fatal("non-web client granted regular API access")
	}
}

func TestSSHSetupCanDiscoverThenLogInOnce(t *testing.T) {
	uid := uint32(os.Getuid())
	const pin = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	request := sshcheck.KeyRequest{Account: sshcheck.Account{Target: sshcheck.Target{Endpoint: "192.168.1.20:22"}, User: "ups"}, Action: sshcheck.Discover}
	path := start(t, uid, monitor.Snapshot{}, nil, nil, func(_ context.Context, q sshcheck.KeyRequest) sshcheck.KeyReply {
		if q.Action == sshcheck.Discover {
			return sshcheck.KeyReply{Result: sshcheck.Discovered, Fingerprint: pin}
		}
		if q.Action == sshcheck.TestPermission && q.Draft == "/sbin/poweroff" && string(q.Secret) == " fixture " && q.Fingerprint == pin {
			return sshcheck.KeyReply{Result: sshcheck.Authenticated, Permission: sshcheck.Allowed}
		}
		if q.Action != sshcheck.TestLogin || string(q.Secret) != " fixture " || q.Fingerprint != pin {
			t.Error("unexpected draft request")
		}
		return sshcheck.KeyReply{Result: sshcheck.Authenticated}
	})
	check := func(want sshcheck.Result) {
		t.Helper()
		reply, err := SSHKey(t.Context(), path, uid, request)
		if err != nil || reply.Result != want {
			t.Fatal(err, reply.Result)
		}
	}
	check(sshcheck.Discovered)
	request.Fingerprint = pin
	request.Action = sshcheck.TestLogin
	request.Purpose = sshcheck.PasswordPurpose
	request.Secret = []byte(" fixture ")
	check(sshcheck.Authenticated)
	check(sshcheck.Busy)
	request.Draft = "/sbin/poweroff"
	if request.Valid() {
		t.Fatal("accepted a command")
	}
	request.Action = sshcheck.TestPermission
	check(sshcheck.Authenticated)
	check(sshcheck.Busy)
	request.Draft = ""
	if request.Valid() {
		t.Fatal("missing draft")
	}
	request.Action = sshcheck.TestLogin
	request.Fingerprint = ""
	if request.Valid() {
		t.Fatal("accepted an unpinned login")
	}
}
