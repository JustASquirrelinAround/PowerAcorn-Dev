package web

import "testing"

func TestLegacyBackupGroups(t *testing.T) {
	data := emptyOperations(t)
	for _, name := range []string{"NAS", "Router"} {
		data.Devices[name] = protectedDevice{UPS: "rack", Adapter: "native-nut", Address: "storage.lan"}
	}
	data.Shutdown["rack"] = shutdownDraft{Target: "NAS", SecondSupply: "backup", Runtime: 10}
	plan := recoveryDraft{Target: "Router", Additional: []string{"NAS"}, Charge: 40, Stability: 3, SecondSupply: "backup"}
	data.Recovery["rack"] = plan
	if err := data.validate(); err != nil {
		t.Fatal(err)
	}
	original := data.Shutdown["rack"]
	for _, change := range []shutdownDraft{
		{Target: "NAS", SecondSupply: "backup", Runtime: 5},
		{Target: "NAS", SecondSupply: "backup", Runtime: 10, Urgent: true},
	} {
		data.Shutdown["rack"] = change
		if data.validate() == nil {
			t.Fatal("paired reserve bypass")
		}
	}
	data.Shutdown["rack"] = original
	for _, extra := range []string{"Router", "unknown"} {
		plan.Additional = []string{extra}
		data.Recovery["rack"] = plan
		if data.validate() == nil {
			t.Fatal("invalid device order")
		}
	}
	plan.Additional = nil
	plan.SecondSupply = "rack"
	data.Recovery["rack"] = plan
	if data.validate() == nil {
		t.Fatal("duplicate source")
	}
}
