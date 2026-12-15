package agent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeModemRunner serves canned mmcli output.
type fakeModemRunner struct {
	responses map[string][]byte
	fail      bool
}

func (f fakeModemRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	if f.fail {
		return nil, errors.New("ModemManager is not running")
	}
	key := ""
	for _, a := range args {
		key += a + " "
	}
	if out, ok := f.responses[key]; ok {
		return out, nil
	}
	return nil, errors.New("unexpected mmcli invocation: " + key)
}

func TestDiscoverModemsUnsupportedIsHonest(t *testing.T) {
	inv := DiscoverModems(context.Background(), fakeModemRunner{fail: true})
	if inv.Supported || inv.Reason == "" || len(inv.Modems) != 0 {
		t.Fatalf("unavailable ModemManager must be honestly unsupported: %+v", inv)
	}
	inv = DiscoverModems(context.Background(), nil)
	if inv.Supported {
		t.Fatal("nil runner must be unsupported")
	}
}

func TestDiscoverModemsInventoryAndDetails(t *testing.T) {
	runner := fakeModemRunner{responses: map[string][]byte{
		"-L --output-json ":   []byte(`{"modem-list":[{"dbus-path":"/org/freedesktop/ModemManager1/Modem/0"}]}`),
		"-m 0 --output-json ": []byte(`{"modem":{"manufacturer":"Quectel","model":"EM120R","state":"connected","operator-name":"LabCell","signal-quality":{"value":74},"generic":{"access-technologies":"5gnr"}}}`),
	}}
	inv := DiscoverModems(context.Background(), runner)
	if !inv.Supported || len(inv.Modems) != 1 {
		t.Fatalf("inventory wrong: %+v", inv)
	}
	m := inv.Modems[0]
	if m.Manufacturer != "Quectel" || m.State != "connected" || m.SignalPercent != 74 || m.Technology != "5gnr" {
		t.Fatalf("detail parse wrong: %+v", m)
	}
}

func TestServeModemsIPC(t *testing.T) {
	h := NewHandler(&fakeObserver{})
	h.EnableModems(fakeModemRunner{fail: true})
	req := httptest.NewRequest(http.MethodGet, ModemPath, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("modems IPC must serve honestly, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"supported":false`) {
		t.Fatalf("unsupported must be stated in the payload: %s", rec.Body.String())
	}
	// Method gate.
	req = httptest.NewRequest(http.MethodPost, ModemPath, nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST must be refused, got %d", rec.Code)
	}
	// Unwired runner is 503, never a fake inventory.
	h2 := NewHandler(&fakeObserver{})
	req = httptest.NewRequest(http.MethodGet, ModemPath, nil)
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unwired must be 503, got %d", rec.Code)
	}
}
