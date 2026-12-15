package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
)

// multiwanQualityEngine extends the shared testEngine with a
// controllable recorded-probe telemetry payload.
type multiwanQualityEngine struct {
	testEngine
	quality map[string]multiwan.ProbeQuality
}

func (e *multiwanQualityEngine) MultiWAN(context.Context) (multiwan.Topology, map[string]multiwan.Selection, map[string]string, map[string]multiwan.ProbeQuality, error) {
	return multiwan.Topology{SchemaVersion: multiwan.SchemaVersion}, map[string]multiwan.Selection{}, map[string]string{}, e.quality, nil
}

// TestMultiwanPayloadCarriesProbeQuality pins the public /api/v1/multiwan
// contract: recorded-probe telemetry reaches the dashboard payload when
// the host reported it, and stays absent (never null, never zeros) when
// it did not.
func TestMultiwanPayloadCarriesProbeQuality(t *testing.T) {
	doGet := func(e Engine) *httptest.ResponseRecorder {
		h := handler(t, e)
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/v1/multiwan", nil)
		r.Host = "127.0.0.1:8080"
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		r.Header.Set("Authorization", "Bearer "+testToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	t.Run("quality is included when the host reported it", func(t *testing.T) {
		e := &multiwanQualityEngine{quality: map[string]multiwan.ProbeQuality{
			"wan-1": {Probes: 20, Failures: 4, LossPercent: 20, RTTUS: 12340},
		}}
		w := doGet(e)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d body %s", w.Code, w.Body.String())
		}
		body := w.Body.String()
		if !strings.Contains(body, `"probeQuality"`) || !strings.Contains(body, `"lossPercent":20`) {
			t.Fatalf("body %s", body)
		}
	})

	t.Run("quality stays absent when the host has no evaluator", func(t *testing.T) {
		w := doGet(&multiwanQualityEngine{})
		if w.Code != http.StatusOK {
			t.Fatalf("status %d body %s", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "probeQuality") {
			t.Fatalf("body must not carry probeQuality: %s", w.Body.String())
		}
	})
}
