package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// safeModeExitEngine extends the shared testEngine with a
// controllable watchdog safe-mode exit surface.
type safeModeExitEngine struct {
	testEngine
	status int
	body   string
	err    error
	calls  int
}

func (e *safeModeExitEngine) WatchdogExitSafeMode(context.Context, ...string) (int, []byte, error) {
	e.calls++
	if e.err != nil {
		return 0, nil, e.err
	}
	return e.status, []byte(e.body), nil
}

// TestWatchdogSafeModeExitProxy pins the operator safe-mode exit
// chain: the public API forwards the POST to the privileged Agent
// with the forwarded identity, relays the Agent's verdict verbatim
// (an honest 403/503 must not be masked as a proxy failure), and
// rejects anything that is not the bare canonical POST.
func TestWatchdogSafeModeExitProxy(t *testing.T) {
	newRequest := func(method, target string, body io.Reader) *http.Request {
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+target, body)
		r.Host = "127.0.0.1:8080"
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		r.Header.Set("Authorization", "Bearer "+testToken)
		return r
	}

	t.Run("POST is forwarded to the agent with the operator token", func(t *testing.T) {
		e := &safeModeExitEngine{status: 200, body: `{"status":"ok"}`}
		h := handler(t, e)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newRequest(http.MethodPost, "/api/v1/watchdog/safe-mode/exit", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("status %d body %s", w.Code, w.Body.String())
		}
		if e.calls != 1 {
			t.Fatalf("engine calls = %d, want 1", e.calls)
		}
		if got := w.Body.String(); got != `{"status":"ok"}` {
			t.Fatalf("body %q", got)
		}
		if ct := w.Header().Get("Content-Type"); ct != "application/json" {
			t.Fatalf("content type %q", ct)
		}
	})

	t.Run("agent refusal is forwarded verbatim, not masked", func(t *testing.T) {
		e := &safeModeExitEngine{status: 503, body: `{"code":"watchdog_persist_failed"}`}
		h := handler(t, e)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newRequest(http.MethodPost, "/api/v1/watchdog/safe-mode/exit", nil))
		if w.Code != 503 {
			t.Fatalf("status %d", w.Code)
		}
		if got := w.Body.String(); got != `{"code":"watchdog_persist_failed"}` {
			t.Fatalf("body %q", got)
		}
	})

	t.Run("agent transport failure maps to agent_unavailable", func(t *testing.T) {
		e := &safeModeExitEngine{err: errors.New("Agent is unavailable")}
		h := handler(t, e)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newRequest(http.MethodPost, "/api/v1/watchdog/safe-mode/exit", nil))
		if w.Code != 503 {
			t.Fatalf("status %d", w.Code)
		}
		if !strings.Contains(w.Body.String(), "agent_unavailable") {
			t.Fatalf("body %q", w.Body.String())
		}
	})

	t.Run("requires the operator token", func(t *testing.T) {
		e := &safeModeExitEngine{status: 200, body: `{"status":"ok"}`}
		h := handler(t, e)
		r := newRequest(http.MethodPost, "/api/v1/watchdog/safe-mode/exit", nil)
		r.Header.Del("Authorization")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("status %d", w.Code)
		}
		if e.calls != 0 {
			t.Fatalf("engine must not be called, calls = %d", e.calls)
		}
	})

	t.Run("GET is rejected", func(t *testing.T) {
		e := &safeModeExitEngine{status: 200, body: `{"status":"ok"}`}
		h := handler(t, e)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newRequest(http.MethodGet, "/api/v1/watchdog/safe-mode/exit", nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status %d", w.Code)
		}
		if allow := w.Header().Get("Allow"); allow != "POST" {
			t.Fatalf("Allow %q", allow)
		}
		if e.calls != 0 {
			t.Fatalf("engine must not be called, calls = %d", e.calls)
		}
	})

	t.Run("body and query are rejected", func(t *testing.T) {
		e := &safeModeExitEngine{status: 200, body: `{"status":"ok"}`}
		h := handler(t, e)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, newRequest(http.MethodPost, "/api/v1/watchdog/safe-mode/exit", strings.NewReader("{}")))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("body case status %d", w.Code)
		}
		w2 := httptest.NewRecorder()
		h.ServeHTTP(w2, newRequest(http.MethodPost, "/api/v1/watchdog/safe-mode/exit?force=1", nil))
		if w2.Code != http.StatusBadRequest {
			t.Fatalf("query case status %d", w2.Code)
		}
		if e.calls != 0 {
			t.Fatalf("engine must not be called, calls = %d", e.calls)
		}
	})
}
