package agent

// Agent-side tests for the acceptance run endpoint: authorization
// gates and the honest result composition (in-process pass/fail,
// catalog intact).

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func acceptanceServe(t *testing.T, h *Handler, method, path, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(""))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeAcceptance(rec, req)
	return rec
}

func TestAcceptanceRunRequiresAuth(t *testing.T) {
	h := &Handler{}
	// No access wired: run must refuse 503.
	if rec := acceptanceServe(t, h, "POST", AcceptancePath+"/run", "tok"); rec.Code != 503 {
		t.Fatalf("run without access: %d %s", rec.Code, rec.Body.String())
	}
	// GET catalog stays open (observability).
	if rec := acceptanceServe(t, h, "GET", AcceptancePath, ""); rec.Code != 200 {
		t.Fatalf("GET catalog: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAcceptanceRunExecutesAndRetains(t *testing.T) {
	h := &Handler{}
	h.EnableAcceptanceAccess(acceptAccess{})
	rec := acceptanceServe(t, h, "POST", AcceptancePath+"/run", "tok")
	if rec.Code != 200 {
		t.Fatalf("run: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"results"`) {
		t.Fatalf("run must return results: %s", rec.Body.String())
	}
	// The retained run must surface in the catalog payload.
	rec = acceptanceServe(t, h, "GET", AcceptancePath, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"lastRun"`) {
		t.Fatalf("catalog must retain the last run: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"runnerImplemented":true`) {
		t.Fatalf("runner must be implemented: %s", rec.Body.String())
	}
}

func TestAcceptanceRunWrongMethod(t *testing.T) {
	h := &Handler{}
	h.EnableAcceptanceAccess(acceptAccess{})
	if rec := acceptanceServe(t, h, "GET", AcceptancePath+"/run", "tok"); rec.Code != 405 {
		t.Fatalf("GET on run: %d %s", rec.Code, rec.Body.String())
	}
}
