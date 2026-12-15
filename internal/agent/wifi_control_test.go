package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/hostapd"
	"github.com/CrazyDuckLab/DuckOS/internal/vault"
	"github.com/CrazyDuckLab/DuckOS/internal/wifi"
)

// wifiFakeSvc implements the exact WifiServiceBoundary seams.
type wifiFakeSvc struct {
	state     string // active | inactive | failed
	conf      string
	exists    bool
	failStart bool
}

func (f *wifiFakeSvc) Observe(_ context.Context) (hostapd.Snapshot, error) {
	s := hostapd.Snapshot{Version: 1, Loaded: true}
	switch f.state {
	case "active":
		s.Active, s.MainPID = true, 101
	case "failed":
		s.Failed = true
	}
	return s, nil
}

func (f *wifiFakeSvc) WriteConfig(conf []byte) ([]byte, bool, error) {
	prev, existed := []byte(f.conf), f.exists
	f.conf, f.exists = string(conf), true
	return prev, existed, nil
}

func (f *wifiFakeSvc) RestoreConfig(prev []byte, existed bool) error {
	if existed {
		f.conf, f.exists = string(prev), true
	} else {
		f.conf, f.exists = "", false
	}
	return nil
}

func (f *wifiFakeSvc) CurrentConfig() ([]byte, bool, error) {
	if !f.exists {
		return nil, false, nil
	}
	return []byte(f.conf), true, nil
}

func (f *wifiFakeSvc) ReloadOrTryRestart(ctx context.Context) (hostapd.Snapshot, error) {
	return f.SetActive(ctx, true)
}

func (f *wifiFakeSvc) SetActive(_ context.Context, active bool) (hostapd.Snapshot, error) {
	if f.failStart {
		return hostapd.Snapshot{}, errors.New("injected start failure")
	}
	if active {
		f.state = "active"
	} else {
		f.state = "inactive"
	}
	return hostapd.Snapshot{Version: 1, Loaded: true, Active: active, MainPID: 101}, nil
}

func (f *wifiFakeSvc) BinaryInstalled() bool { return true }

var _ WifiServiceBoundary = (*wifiFakeSvc)(nil)

// wifiFakeVault resolves any reference to a fixed passphrase.
type wifiFakeVault struct{ pass string }

func (r wifiFakeVault) Resolve(_ context.Context, _ vault.Reference) ([]byte, error) {
	return []byte(r.pass), nil
}

var _ WifiSecretResolver = wifiFakeVault{}

func supportedCap() wifi.Capability {
	return wifi.Capability{
		Supported: true, Driver: "mac80211_hwsim", Interface: "uap0",
		Bands: []wifi.Band{wifi.Band2G}, RegDomain: "DE",
	}
}

func apFor(id string) wifi.AP {
	return wifi.AP{
		ID: id, Name: "Lab", SSID: "duck-" + id, Interface: "uap0",
		Band: wifi.Band2G, Channel: 6, Security: wifi.SecurityWPA2PSK,
		PassphraseRef: `{"id":"` + strings.Repeat("a", 32) + `","revision":"` + strings.Repeat("b", 32) + `","keyId":"` + strings.Repeat("c", 32) + `","purpose":"wifi-ap"}`, Enabled: true,
	}
}

func fakeIwRun() func(ctx context.Context, name string, args ...string) ([]byte, error) {
	return func(ctx context.Context, name string, args ...string) ([]byte, error) {
		switch {
		case len(args) == 1 && args[0] == "dev":
			return []byte(`[{"ifname":"uap0","iftype":"AP","wiphy":0}]`), nil
		case len(args) == 1 && args[0] == "phy":
			return []byte(`[{"bands":{"2GHz":{"frequencies":{"2412":{"disabled":false},"2437":{"disabled":false}}}}}]`), nil
		case len(args) >= 2 && args[0] == "reg" && args[1] == "get":
			return []byte("country DE: DFS-ETSI\n"), nil
		}
		return []byte{}, nil
	}
}

func TestApplyBringsUpPlannedAP(t *testing.T) {
	dir := privateTestDir(t)
	top, err := wifi.Build([]wifi.AP{apFor("home")}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := wifi.SaveTopology(dir, top); err != nil {
		t.Fatal(err)
	}
	svc := &wifiFakeSvc{state: "inactive"}
	host := &WifiControlHost{
		Dir:     dir,
		Service: svc,
		Prober:  WifiProber{Run: fakeIwRun()},
		Secrets: wifiFakeVault{pass: "supersecret1"},
	}
	st, applyErr := host.Apply(context.Background())
	if applyErr != nil {
		t.Fatalf("apply: %v cap=%+v lastErr=%q", applyErr, st.Capability, st.LastError)
	}
	if st.Health["home"] != wifi.HealthEnabled {
		t.Logf("DEBUG cap=%+v lastErr=%q", st.Capability, st.LastError)
		t.Fatalf("health = %v, want enabled", st.Health["home"])
	}
	if !strings.Contains(svc.conf, "ssid=duck-home") || !strings.Contains(svc.conf, "wpa_passphrase=supersecret1") {
		t.Fatalf("rendered config missing material:\n%s", svc.conf)
	}
	if svc.state != "active" {
		t.Fatalf("service state = %s", svc.state)
	}
}

func TestApplyMixedSecurityRendersBothKeyMgmts(t *testing.T) {
	dir := privateTestDir(t)
	ap := apFor("dual")
	ap.Security = wifi.SecurityWPA2WPA3
	top, _ := wifi.Build([]wifi.AP{ap}, time.Now())
	_ = wifi.SaveTopology(dir, top)
	svc := &wifiFakeSvc{}
	host := &WifiControlHost{
		Dir: dir, Service: svc,
		Prober:  WifiProber{Run: fakeIwRun()},
		Secrets: wifiFakeVault{pass: "supersecret1"},
	}
	if _, err := host.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(svc.conf, "wpa_key_mgmt=WPA-PSK SAE") ||
		!strings.Contains(svc.conf, "sae_password=supersecret1") {
		t.Fatalf("mixed mode not rendered:\n%s", svc.conf)
	}
}

func TestApplyRollsBackOnFailure(t *testing.T) {
	dir := privateTestDir(t)
	top, _ := wifi.Build([]wifi.AP{apFor("home")}, time.Now())
	_ = wifi.SaveTopology(dir, top)
	svc := &wifiFakeSvc{state: "active", conf: "#old\n", exists: true, failStart: true}
	host := &WifiControlHost{
		Dir:     dir,
		Service: svc,
		Prober:  WifiProber{Run: fakeIwRun()},
		Secrets: wifiFakeVault{pass: "supersecret1"},
	}
	if _, err := host.Apply(context.Background()); err == nil {
		t.Fatal("expected apply failure")
	}
	if svc.conf != "#old\n" || !svc.exists {
		t.Fatalf("rollback did not restore previous config: %q exists=%v", svc.conf, svc.exists)
	}
	if svc.state != "active" {
		t.Fatal("rollback must restore the previous running state")
	}
}

func TestUnsupportedHonestReasons(t *testing.T) {
	dir := privateTestDir(t)
	ap := apFor("home")
	ap.Band = wifi.Band5G
	ap.Channel = 36
	top, err := wifi.Build([]wifi.AP{ap}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_ = wifi.SaveTopology(dir, top)
	svc := &wifiFakeSvc{}
	host := &WifiControlHost{
		Dir:     dir,
		Service: svc,
		Prober:  WifiProber{Run: fakeIwRun()},
		Secrets: wifiFakeVault{pass: "supersecret1"},
	}
	st, _ := host.Apply(context.Background())
	if st.Health["home"] != wifi.HealthUnsupported {
		t.Fatalf("band gate = %v, want unsupported", st.Health["home"])
	}
	if svc.state == "active" {
		t.Fatal("nothing should run for an unsupported plan")
	}
}

func TestEnterpriseSecurityUnsupportedHonest(t *testing.T) {
	dir := privateTestDir(t)
	ap := apFor("corp")
	ap.Security = wifi.SecurityWPA3Enterprise
	top, _ := wifi.Build([]wifi.AP{ap}, time.Now())
	_ = wifi.SaveTopology(dir, top)
	host := &WifiControlHost{
		Dir:     dir,
		Service: &wifiFakeSvc{},
		Prober:  WifiProber{Run: fakeIwRun()},
	}
	st, _ := host.Apply(context.Background())
	if st.Health["corp"] != wifi.HealthUnsupported {
		t.Fatalf("enterprise gate = %v", st.Health["corp"])
	}
}

func TestNeverConfiguredStopsOrphanedUnit(t *testing.T) {
	dir := privateTestDir(t)
	svc := &wifiFakeSvc{state: "active", conf: "stale", exists: true}
	host := &WifiControlHost{
		Dir:     dir,
		Service: svc,
		Prober:  WifiProber{Run: fakeIwRun()},
	}
	st, _ := host.Apply(context.Background())
	if svc.state == "active" {
		t.Fatal("orphaned unit must be stopped when no plan exists")
	}
	if svc.exists {
		t.Fatal("stale config with secrets must be removed")
	}
	if st.HasAPs != 0 {
		t.Fatalf("HasAPs = %d", st.HasAPs)
	}
}

func TestCorruptPlanRefused(t *testing.T) {
	dir := privateTestDir(t)
	if err := os.WriteFile(filepath.Join(dir, wifi.TopologyFileName), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	svc := &wifiFakeSvc{}
	host := &WifiControlHost{Dir: dir, Service: svc, Prober: WifiProber{Run: fakeIwRun()}}
	st, _ := host.Apply(context.Background())
	if !strings.Contains(st.LastError, "unreadable") {
		t.Fatalf("corrupt plan must be reported, got %q", st.LastError)
	}
	if svc.state != "" {
		t.Fatal("corrupt plan must never drive the unit")
	}
}

func TestDisabledAPStaysDown(t *testing.T) {
	dir := privateTestDir(t)
	ap := apFor("home")
	ap.Enabled = false
	top, _ := wifi.Build([]wifi.AP{ap}, time.Now())
	_ = wifi.SaveTopology(dir, top)
	svc := &wifiFakeSvc{state: "active", conf: "x", exists: true}
	host := &WifiControlHost{
		Dir:     dir,
		Service: svc,
		Prober:  WifiProber{Run: fakeIwRun()},
		Secrets: wifiFakeVault{pass: "supersecret1"},
	}
	st, _ := host.Apply(context.Background())
	if st.Health["home"] != wifi.HealthDisabled {
		t.Fatalf("disabled gate = %v", st.Health["home"])
	}
	if svc.state != "inactive" {
		t.Fatal("convergeNone must stop the unit for a disabled-only plan")
	}
	if svc.exists {
		t.Fatal("config must be removed for a disabled-only plan")
	}
}

func TestStationIDForBounded(t *testing.T) {
	if got := stationIDFor("AA:BB:CC:DD:EE:FF"); got != "st-aabbccddeeff" {
		t.Fatalf("station id = %q", got)
	}
}

func TestParseIwStationsBounded(t *testing.T) {
	raw := []byte(`[{"mac":"AA:BB:CC:DD:EE:01","signal":-47.50,"connected_time":125}]`)
	got, err := parseIwStations(raw, "uap0")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].MAC != "aa:bb:cc:dd:ee:01" || got[0].Signal != -47 || got[0].BSS != "uap0" {
		t.Fatalf("parsed %+v", got[0])
	}
	if _, err := parseIwStations([]byte(""), "uap0"); err != nil {
		t.Fatalf("empty output must be honest empty: %v", err)
	}
}
