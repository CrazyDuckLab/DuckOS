package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/diagjob"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

func TestNetToolsRunMatrix(t *testing.T) {
	store := diagjob.NewStore()
	var seenArgv []string
	h := NewNetToolsHost(store)
	h.Runner = func(_ context.Context, name string, args ...string) ([]byte, error) {
		seenArgv = append(seenArgv, name+" "+strings.Join(args, " "))
		if name == "ping" && strings.Join(args, " ") == "-c 4 -W 2 unreachable.test" {
			return []byte("ping: unreachable"), errors.New("exit 1")
		}
		return []byte("output line 1\noutput line 2\n"), nil
	}
	access := identity.ForwardedAccess{Secret: strings.Repeat("s", 48)}
	h.Access = access
	handler := &Handler{}
	handler.EnableNetTools(h)
	token := identity.ForwardedToken(access.Secret, identity.User{Username: "owner", Role: identity.Owner})

	do := func(method, path, body, tok string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// dig success stores a job.
	res := do(http.MethodPost, NetToolsRunPath, `{"tool":"dig","target":"example.test"}`, token)
	if res.Code != 200 {
		t.Fatalf("dig status %d body %s", res.Code, res.Body.String())
	}
	var job diagjob.Job
	if err := json.Unmarshal(res.Body.Bytes(), &job); err != nil || job.Status != diagjob.StatusSucceeded {
		t.Fatalf("job body %s", res.Body.String())
	}
	if !strings.Contains(strings.Join(seenArgv, "\n"), "dig +time=2 +tries=1 example.test") {
		t.Fatalf("argv %v", seenArgv)
	}

	// ping to an unreachable target: exit 1 output is the honest
	// diagnostic and is stored as succeeded.
	res = do(http.MethodPost, NetToolsRunPath, `{"tool":"ping","target":"unreachable.test"}`, token)
	if res.Code != 200 {
		t.Fatalf("ping status %d", res.Code)
	}

	// Non-canonical target refused pre-exec.
	before := len(seenArgv)
	res = do(http.MethodPost, NetToolsRunPath, `{"tool":"ping","target":"bad host; rm -rf"}`, token)
	if res.Code != 422 || !strings.Contains(res.Body.String(), "canonical host") {
		t.Fatalf("bad target %d %s", res.Code, res.Body.String())
	}
	if len(seenArgv) != before {
		t.Fatal("exec must not run for a refused target")
	}

	// Unknown tool refused.
	res = do(http.MethodPost, NetToolsRunPath, `{"tool":"nc","target":"example.test"}`, token)
	if res.Code != 422 {
		t.Fatalf("unknown tool status %d", res.Code)
	}

	// No token 401.
	res = do(http.MethodPost, NetToolsRunPath, `{"tool":"dig","target":"example.test"}`, "")
	if res.Code != 401 {
		t.Fatalf("no-token status %d", res.Code)
	}
	// GET 405.
	res = do(http.MethodGet, NetToolsRunPath, "", token)
	if res.Code != 405 {
		t.Fatalf("GET status %d", res.Code)
	}
}
