package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/engine"
)

// upgradeRefusalEngine extends the shared testEngine with a
// controllable stage/activate/rollback surface.
type upgradeRefusalEngine struct {
	testEngine
	stageResult []byte
	stageErr    error
	calls       int
}

func (e *upgradeRefusalEngine) UpgradeStage(_ context.Context, _ string, _ []byte) ([]byte, error) {
	e.calls++
	if e.stageErr != nil {
		return nil, e.stageErr
	}
	return e.stageResult, nil
}

// TestUpgradeStageRefusalForwarding pins the public API behavior for
// an agent-side stage refusal: the agent's HTTP status, problem code
// and reason reach the operator verbatim (422 + stage_refused), while
// a transport failure still maps to the generic 503 agent_unavailable.
func TestUpgradeStageRefusalForwarding(t *testing.T) {
	newRequest := func(body string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/v1/upgrade/stage", strings.NewReader(body))
		r.Host = "127.0.0.1:8080"
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		r.Header.Set("Authorization", "Bearer "+testToken)
		return r
	}

	t.Run("agent refusal is forwarded with its own status and code", func(t *testing.T) {
		e := &upgradeRefusalEngine{
			stageErr: &engine.UpgradeRefusal{
				Status:  http.StatusUnprocessableEntity,
				Code:    "stage_refused",
				Message: "signature verification failed",
			},
		}
		h := handler(t, e)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newRequest(`{}`))
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status %d body %s", w.Code, w.Body.String())
		}
		body := w.Body.String()
		if !strings.Contains(body, "stage_refused") || !strings.Contains(body, "signature verification failed") {
			t.Fatalf("body %q", body)
		}
	})

	t.Run("transport failure stays agent_unavailable", func(t *testing.T) {
		e := &upgradeRefusalEngine{stageErr: errors.New("Agent is unavailable")}
		h := handler(t, e)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newRequest(`{}`))
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("status %d", w.Code)
		}
		if !strings.Contains(w.Body.String(), "agent_unavailable") {
			t.Fatalf("body %q", w.Body.String())
		}
	})

	t.Run("success passes through", func(t *testing.T) {
		e := &upgradeRefusalEngine{stageResult: []byte(`{"result":"staged"}`)}
		h := handler(t, e)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newRequest(`{}`))
		if w.Code != http.StatusOK {
			t.Fatalf("status %d body %s", w.Code, w.Body.String())
		}
		if got := w.Body.String(); got != `{"result":"staged"}` {
			t.Fatalf("body %q", got)
		}
	})
}
