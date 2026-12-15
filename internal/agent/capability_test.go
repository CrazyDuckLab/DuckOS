package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/wifi"
)

func wifiFixtures(t *testing.T) (string, string, string) {
	t.Helper()
	devJSON := `[{"ifname":"wlan0","iftype":"AP","wiphy":0},{"ifname":"phy0-ap1","iftype":"AP","wiphy":0}]`
	phyJSON := `[{"wiphy":0,"bands":{"Band 1":{"frequencies":{"2412":{"disabled":false},"2437":{"disabled":false}}},"Band 2":{"frequencies":{"5180":{"disabled":false},"5500":{"disabled":true}}}}}]`
	regGet := "global country DE: DFS-ETSI\n\t(2402 - 2482 @ 40), (N/A, 20), (N/A)\n"
	return devJSON, phyJSON, regGet
}

func TestWifiProberDetectsRadiosAndBands(t *testing.T) {
	devJSON, phyJSON, regGet := wifiFixtures(t)
	p := WifiProber{Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		switch {
		case name == "iw" && len(args) == 1 && args[0] == "dev":
			return []byte(devJSON), nil
		case name == "iw" && len(args) == 1 && args[0] == "phy":
			return []byte(phyJSON), nil
		case name == "iw" && len(args) == 2 && args[0] == "reg":
			return []byte(regGet), nil
		}
		return nil, errors.New("unexpected probe")
	}}
	cap, topology, err := p.Detect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !cap.Supported {
		t.Fatalf("radios present: capability must be supported: %+v", cap)
	}
	if len(topology.APs) != 0 {
		t.Fatal("detection must not synthesize configured APs")
	}
	bands := map[wifi.Band]bool{}
	for _, b := range cap.Bands {
		bands[b] = true
	}
	if !bands[wifi.Band2G] || !bands[wifi.Band5G] || bands[wifi.Band6G] {
		t.Fatalf("band mapping wrong: %+v", cap.Bands)
	}
	if cap.RegDomain != "DE" {
		t.Fatalf("regulatory domain must be DE, got %q", cap.RegDomain)
	}
}

func TestWifiProberHonestUnsupportedWithoutRadios(t *testing.T) {
	p := WifiProber{Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("[]"), nil
	}}
	cap, _, err := p.Detect(context.Background())
	if err != nil || cap.Supported || cap.Reason == "" {
		t.Fatalf("no radios must be unsupported with a reason: %+v %v", cap, err)
	}
}

func TestWifiProberHonestUnsupportedWithoutIw(t *testing.T) {
	p := WifiProber{IwBinary: "/nonexistent/iw"}
	cap, _, err := p.Detect(context.Background())
	if err != nil || cap.Supported {
		t.Fatalf("missing iw must be unsupported: %+v %v", cap, err)
	}
	if !strings.Contains(cap.Reason, "iw is not installed") {
		t.Fatalf("reason must name the missing dependency: %q", cap.Reason)
	}
}

func TestWifiProberDetectionFailureIsNotFatal(t *testing.T) {
	p := WifiProber{Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return nil, errors.New("boom")
	}}
	cap, _, err := p.Detect(context.Background())
	if err != nil {
		t.Fatalf("probe failure must degrade, not error: %v", err)
	}
	if cap.Supported {
		t.Fatal("failed detection must not claim support")
	}
}

func TestParseRegDomainVariants(t *testing.T) {
	for raw, want := range map[string]string{
		"global country US: DFS-FCC\n": "US",
		"country 00: DFS-ETSI\n":       "00",
		"nothing here\n":               "",
	} {
		if got := parseRegDomain([]byte(raw)); got != want {
			t.Fatalf("parseRegDomain(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestCapabilityReportDeterministicAndHonest(t *testing.T) {
	dir := t.TempDir()
	p := &CapabilityProber{StateDir: dir, WifiProber: WifiProber{IwBinary: "/nonexistent/iw"}, BinaryOverrides: map[string]string{"mmcli": "", "nft": "", "hostapd": "", "iw": ""}}
	first := p.Detect(context.Background())
	second := p.Detect(context.Background())
	if first.ProbedAt != second.ProbedAt {
		t.Fatal("detection must be cached for the process lifetime")
	}
	if first.Architecture == "" || first.Binaries == nil {
		t.Fatal("report must carry architecture and binary facts")
	}
	if first.Wireless.Supported {
		t.Fatal("wireless must be honestly unsupported without radios")
	}
	if first.Cellular.Supported {
		t.Fatal("cellular must be honestly unsupported without mmcli")
	}
	st := first.Storage
	if st.Path != dir || st.Unavailable != "" {
		t.Fatalf("storage fact must observe the state dir: %+v", st)
	}
	if st.FreeBytes == 0 || st.TotalBytes == 0 {
		t.Fatalf("storage facts must be observed: %+v", st)
	}
	raw, err := p.ServeCapability(context.Background())
	if err != nil || !strings.Contains(string(raw), `"schemaVersion":"1"`) {
		t.Fatalf("serve capability failed: %v", err)
	}
}

func TestServeCapabilityIPC(t *testing.T) {
	h := NewHandler(&fakeObserver{})
	h.EnableCapability(&CapabilityProber{StateDir: t.TempDir(), WifiProber: WifiProber{IwBinary: "/nonexistent/iw"}})
	req := httptest.NewRequest(http.MethodGet, CapabilityPath, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities IPC must serve, got %d", rec.Code)
	}
	var report CapabilityReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != "1" {
		t.Fatalf("unexpected report: %+v", report)
	}

	// Missing prober degrades honestly.
	h2 := NewHandler(&fakeObserver{})
	req2 := httptest.NewRequest(http.MethodGet, CapabilityPath, nil)
	rec2 := httptest.NewRecorder()
	h2.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing prober must be 503, got %d", rec2.Code)
	}
}
