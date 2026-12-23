package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"poweracorn/internal/monitor"
)

func TestImportUPSInventoryFromReviewedLocalNUT(t *testing.T) {
	snap := monitor.Snapshot{Source: "nut", Quality: "fresh", Devices: []monitor.Device{
		{ID: "rack", State: "online", Details: map[string]string{
			"ups.model": "Rack UPS", "driver.name": "usbhid-ups", "driver.parameter.password": "fixture-only-secret",
		}},
		{ID: "network", State: "unknown", Details: map[string]string{
			"ups.mfr": "Manufacturer", "driver.name": "snmp-ups", "ups.model": "invalid\nlabel",
		}},
	}}
	s, session := installedFixture(t, &snap)
	if err := s.names.save("rack", "Server rack"); err != nil {
		t.Fatal(err)
	}
	const origin = "https://" + Host
	get := func(path string, c *http.Cookie) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, installedRequest("GET", path, "", c, nil))
		return w
	}
	post := func(requestOrigin string, c *http.Cookie, review string, ids ...string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		fields := url.Values{"review": {review}, "id": ids}
		s.ServeHTTP(w, installedRequest("POST", "/api/v1/nut-import", requestOrigin, c, fields))
		return w
	}
	if w := get("/api/v1/nut-import", nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := get("/api/v1/nut-import", session)
	var preview struct {
		Devices []inventoryDevice
		Review  string
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &preview) != nil || len(preview.Devices) != 2 ||
		preview.Devices[0].ID != "network" || preview.Devices[0].Model != "" || strings.Contains(w.Body.String(), "fixture-only-secret") {
		t.Fatal(w.Code, w.Body)
	}
	for _, tc := range []struct {
		origin string
		cookie *http.Cookie
		ids    []string
		want   int
	}{
		{origin, nil, []string{"rack"}, 401},
		{"https://external.invalid", session, []string{"rack"}, 403},
		{origin, session, nil, 400},
		{origin, session, []string{"rack", "rack"}, 400},
		{origin, session, []string{"unseen"}, 400},
	} {
		if w := post(tc.origin, tc.cookie, preview.Review, tc.ids...); w.Code != tc.want {
			t.Fatalf("got %d, want %d (%s)", w.Code, tc.want, w.Body)
		}
	}
	// Reordering and ordinary telemetry changes should leave a valid review intact.
	snap.Devices[0], snap.Devices[1] = snap.Devices[1], snap.Devices[0]
	snap.Devices[1].State = "on battery"
	w = post(origin, session, preview.Review, "rack")
	if w.Code != 200 || strings.Contains(w.Body.String(), "network") {
		t.Fatal(w.Code, w.Body)
	}
	if w := post(origin, session, preview.Review, "rack"); w.Code != 200 {
		t.Fatal("retry failed", w.Code, w.Body)
	}
	snap.Devices = snap.Devices[:1]
	if w := post(origin, session, preview.Review, "network"); w.Code != 409 {
		t.Fatal("accepted changed inventory", w.Code, w.Body)
	}
	snap.Quality = "stale"
	if w := get("/api/v1/nut-import", session); w.Code != 503 {
		t.Fatal("preview used stale readings", w.Code)
	}
	if w := post(origin, session, preview.Review, "network"); w.Code != 409 {
		t.Fatal("import used stale readings", w.Code)
	}
	if w := get("/api/v1/ups-inventory", nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	restarted := inventoryStore{dir: s.inventory.dir}
	records, err := restarted.load()
	if err != nil || len(records) != 1 || records[0].ID != "rack" || records[0].Model != "Rack UPS" {
		t.Fatal(records, err)
	}
	w = get("/api/v1/ups-inventory", session)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Rack UPS") || strings.Contains(w.Body.String(), "network") {
		t.Fatal(w.Code, w.Body)
	}
	if names, err := s.names.load(); err != nil || names["rack"] != "Server rack" {
		t.Fatal(names, err)
	}
	info, err := os.Stat(filepath.Join(s.inventory.dir, inventoryFile))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("UPS inventory file is missing or has unexpected permissions", err)
	}
}

func TestInventoryWritesRetainConcurrentSelections(t *testing.T) {
	store := inventoryStore{dir: t.TempDir()}
	var operations sync.WaitGroup
	for _, device := range []inventoryDevice{{ID: "rack"}, {ID: "network"}} {
		operations.Go(func() {
			if _, err := store.save([]inventoryDevice{device}); err != nil {
				t.Error(err)
			}
		})
	}
	operations.Wait()
	records, err := store.load()
	if err != nil || len(records) != 2 || records[0].ID != "network" || records[1].ID != "rack" {
		t.Fatal(records, err)
	}
}

func TestDemoCannotUseInstalledInventory(t *testing.T) {
	s, _ := fixture()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest(http.MethodGet, "/api/v1/nut-import", "", nil, nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}
