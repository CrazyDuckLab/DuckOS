package agent

import (
	"context"
	"errors"
	"github.com/CrazyDuckLab/DuckOS/internal/cellular"
	"github.com/CrazyDuckLab/DuckOS/internal/wifi"
	"strings"
	"testing"
	"time"
)

func TestWifiObservationDoesNotMutateRuntime(t *testing.T) {
	dir := privateTestDir(t)
	top, err := wifi.Build([]wifi.AP{apFor("home")}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := wifi.SaveTopology(dir, top); err != nil {
		t.Fatal(err)
	}
	svc := &wifiFakeSvc{state: "inactive"}
	host := &WifiControlHost{Dir: dir, Service: svc, Prober: WifiProber{Run: fakeIwRun()}, Secrets: wifiFakeVault{pass: "synthetic-pass"}}
	if _, err := host.Wifi(context.Background()); err != nil {
		t.Fatal(err)
	}
	if svc.state != "inactive" || svc.exists {
		t.Fatal("GET status performed privileged mutation")
	}
}
func TestCellularStateDoesNotConfuseTransitions(t *testing.T) {
	for raw, want := range map[string]cellular.ConnectionState{"disconnected": cellular.StateIdle, "disconnecting": cellular.StateDisconnecting, "connecting": cellular.StateConnecting, "connected": cellular.StateConnected, "enabled": cellular.StateRegistered} {
		if got := cellularState(raw); got != want {
			t.Errorf("%s: got %s want %s", raw, got, want)
		}
	}
}

func TestProductionRadioControlsRefuseImmediateMutation(t *testing.T) {
	svc := &wifiFakeSvc{state: "inactive"}
	h := &WifiControlHost{Dir: privateTestDir(t), Service: svc, Prober: WifiProber{Run: fakeIwRun()}, RequireSafeApply: true}
	if _, err := h.Apply(context.Background()); !errors.Is(err, ErrRadioSafeApply) {
		t.Fatalf("wifi activation admitted: %v", err)
	}
	if svc.state != "inactive" || svc.exists {
		t.Fatal("gated wifi changed runtime")
	}
	mm := &scriptableMM{}
	c := NewModemControl(privateTestDir(t), mm)
	c.RequireSafeApply = true
	if _, err := c.Connect(context.Background(), ""); !errors.Is(err, ErrRadioSafeApply) {
		t.Fatalf("cellular activation admitted: %v", err)
	}
	if _, err := c.Disconnect(context.Background()); !errors.Is(err, ErrRadioSafeApply) {
		t.Fatalf("cellular teardown admitted: %v", err)
	}
	if len(mm.steps) != 0 {
		t.Fatal("gated cellular executed mmcli")
	}
}
func TestWifiReferenceIsPurposeAndRevisionBound(t *testing.T) {
	for _, ref := range []string{`{"id":"wifi-home","purpose":"wifi-ap"}`, `{"id":"` + strings.Repeat("a", 32) + `","revision":"` + strings.Repeat("b", 32) + `","keyId":"` + strings.Repeat("c", 32) + `","purpose":"tls-private"}`} {
		if _, err := parseVaultRef(ref); err == nil {
			t.Fatal("incomplete or cross-purpose reference accepted")
		}
	}
}

func TestRealIwTextAndCanonicalModemDiscovery(t *testing.T) {
	raw := []byte("phy#0\n\tInterface wlan0\n\t\tifindex 5\n\t\ttype managed\n")
	devs, err := parseIwDevices(raw)
	if err != nil || len(devs) != 1 || devs[0].Ifname != "wlan0" {
		t.Fatalf("iw text inventory: %+v %v", devs, err)
	}
	bands := parseIwBands([]byte("Wiphy phy0\n\tSupported interface modes:\n\t\t * managed\n\t\t * AP\n\tBand 1:\n\t\tFrequencies:\n\t\t\t* 2412 MHz [1] (20.0 dBm)\n\t\t\t* 5180 MHz [36] (disabled)\n"))
	if !bands[wifi.Band2G] || bands[wifi.Band5G] {
		t.Fatalf("iw text frequencies: %v", bands)
	}
	list, err := parseIwStations([]byte("Station aa:bb:cc:dd:ee:01 (on wlan0)\n\tsignal: -52 dBm\n\tconnected time: 12 seconds\n"), "wlan0")
	if err != nil || len(list) != 1 || list[0].Signal != -52 {
		t.Fatalf("iw text stations: %+v %v", list, err)
	}
	mm := &scriptableMM{responses: map[string][]byte{"-L --output-json": []byte(`{"modem-list":["/org/freedesktop/ModemManager1/Modem/0"]}`), "-m 0 --output-json": []byte(mmDetailJSON)}}
	inv := DiscoverModems(context.Background(), mm)
	if len(inv.Modems) != 1 {
		t.Fatalf("canonical ModemManager list not discovered: %+v", inv)
	}
}

func TestUnsupportedAPCannotStopExistingRuntime(t *testing.T) {
	dir := privateTestDir(t)
	ap := apFor("home")
	ap.Band = wifi.Band5G
	ap.Channel = 36
	top, err := wifi.Build([]wifi.AP{ap}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err = wifi.SaveTopology(dir, top); err != nil {
		t.Fatal(err)
	}
	svc := &wifiFakeSvc{state: "active", conf: "original", exists: true}
	h := &WifiControlHost{Dir: dir, Service: svc, Prober: WifiProber{Run: fakeIwRun()}, Secrets: wifiFakeVault{pass: "synthetic-pass"}}
	if _, err := h.Apply(context.Background()); err == nil {
		t.Fatal("unsupported apply reported success")
	}
	if svc.state != "active" || svc.conf != "original" || !svc.exists {
		t.Fatal("unsupported plan changed the existing AP")
	}
}
func TestPhyBandsCannotBeBorrowedFromAnotherRadio(t *testing.T) {
	raw := []byte("Wiphy phy0\n\tSupported interface modes:\n\t\t * managed\n\tBand 1:\n\t\t* 2412 MHz [1] (20.0 dBm)\nWiphy phy1\n\tSupported interface modes:\n\t\t * AP\n\tBand 1:\n\t\t* 5180 MHz [36] (20.0 dBm)\n")
	if len(parseIwBandsFor(raw, 0)) != 0 {
		t.Fatal("station-only radio borrowed another AP capability")
	}
	if !parseIwBandsFor(raw, 1)[wifi.Band5G] {
		t.Fatal("selected AP phy not observed")
	}
}

func TestCanonicalModemDetailAndUnlockCountersAreNotLockEvidence(t *testing.T) {
	mm := &scriptableMM{responses: map[string][]byte{"-m 0 --output-json": []byte(`{"modem":{"generic":{"manufacturer":"Synthetic","model":"DataModem","state":"registered","access-technologies":["lte","5gnr"],"signal-quality":{"value":"73"}},"3gpp":{"operator-name":"Lab"}}}`)}}
	view, err := modemDetail(context.Background(), mm, "/org/freedesktop/ModemManager1/Modem/0")
	if err != nil || view.Manufacturer != "Synthetic" || view.SignalPercent != 73 || view.Technology != "lte, 5gnr" {
		t.Fatalf("canonical readback: %+v %v", view, err)
	}
	if reSIMPIN.MatchString("           | unlock retries: sim-pin (3), sim-puk (10)") {
		t.Fatal("unlock counter mislabeled a ready SIM as locked")
	}
	if !reSIMPIN.MatchString("           | lock: sim-pin") {
		t.Fatal("actual SIM lock was ignored")
	}
}

func TestCellularObservationPreservesExactTypedNetPort(t *testing.T) {
	mm := &scriptableMM{responses: map[string][]byte{"-L --output-json": modemInventoryJSON("0"), "-m 0": []byte("Status | state: registered\n System | ports: cdc-wdm0 (qmi), wwan0qmi0 (net), ttyUSB0 (at)\n")}}
	c := &ModemControl{Dir: privateTestDir(t), Runner: mm, now: time.Now}
	st, err := c.Status(context.Background())
	if err != nil || st.Interface != "wwan0qmi0" {
		t.Fatalf("net-port name was guessed or truncated: %+v %v", st, err)
	}
}
