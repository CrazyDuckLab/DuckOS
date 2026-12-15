package xray

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// permissiveAccess wires a minimal Access for API-level tests. The
// access seam is exercised by the b06 suite; these tests pin the
// subscription surface contract itself. An empty token is refused.
type permissiveAccess struct{}

func (permissiveAccess) Authorize(token string, _ identity.Permission) (identity.User, error) {
	if token == "" {
		return identity.User{}, errors.New("missing bearer token")
	}
	return identity.User{Username: "operator", Role: identity.Owner}, nil
}

// TestSubscriptionsGETListsCatalog pins the read surface the
// subscriptions editor consumes: GET /xray/v1/subscriptions returns
// the catalog's subscriptions as a JSON array (never null), POST
// upserts a validated subscription through the catalog mutation
// (signature + expiry validation), and DELETE removes it. The full
// round trip exercises the same surface the dashboard uses.
func TestSubscriptionsGETListsCatalog(t *testing.T) {
	api := &API{Catalog: mustOpenCatalog(t, t.TempDir()), Access: permissiveAccess{}, Prefix: "/xray/v1/"}
	srv := httptest.NewServer(api)
	defer srv.Close()
	do := func(method, path, body string) *http.Response {
		t.Helper()
		var rd *strings.Reader
		if body != "" {
			rd = strings.NewReader(body)
		} else {
			rd = strings.NewReader("")
		}
		req, _ := http.NewRequest(method, srv.URL+path, rd)
		req.Header.Set("Authorization", "Bearer operator-token")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	// Empty catalog renders an array, not null.
	res := do(http.MethodGet, "/xray/v1/subscriptions", "")
	if res.StatusCode != 200 {
		t.Fatalf("GET status %d", res.StatusCode)
	}
	var raw []json.RawMessage
	if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	res.Body.Close()
	if raw == nil {
		t.Fatal("GET must render [] not null")
	}

	// Create a subscription with one profile.
	body := `{"id":"0123456789abcdef0123456789abcdef","name":"family-plan","profileIds":["aabbccddeeff00112233445566778899"],"enabled":true}`
	res = do(http.MethodPost, "/xray/v1/subscriptions", body)
	if res.StatusCode != 201 {
		t.Fatalf("POST status %d body", res.StatusCode)
	}
	res.Body.Close()

	// GET now carries it.
	res = do(http.MethodGet, "/xray/v1/subscriptions", "")
	var subs []Subscription
	if err := json.NewDecoder(res.Body).Decode(&subs); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	res.Body.Close()
	if len(subs) != 1 || subs[0].ID != "0123456789abcdef0123456789abcdef" || len(subs[0].ProfileIDs) != 1 {
		t.Fatalf("list = %+v", subs)
	}

	// An invalid subscription (bad expiry) is refused without persisting.
	res = do(http.MethodPost, "/xray/v1/subscriptions",
		`{"id":"fedcba9876543210fedcba9876543210","name":"bad-one","profileIds":["aabbccddeeff00112233445566778899"],"enabled":true,"expiresAt":"not-a-time"}`)
	if res.StatusCode != 422 {
		t.Fatalf("invalid POST status %d", res.StatusCode)
	}
	res.Body.Close()

	// DELETE removes it; the list is empty again.
	res = do(http.MethodDelete, "/xray/v1/subscriptions/0123456789abcdef0123456789abcdef", "")
	if res.StatusCode != 200 {
		t.Fatalf("DELETE status %d", res.StatusCode)
	}
	res.Body.Close()
	res = do(http.MethodGet, "/xray/v1/subscriptions", "")
	if err := json.NewDecoder(res.Body).Decode(&subs); err != nil {
		t.Fatalf("decode after delete: %v", err)
	}
	res.Body.Close()
	if len(subs) != 0 {
		t.Fatalf("list after delete = %+v", subs)
	}

	// Method contract: PUT is refused with the full allow list.
	res = do(http.MethodPut, "/xray/v1/subscriptions", `{}`)
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("PUT status %d", res.StatusCode)
	}
	if allow := res.Header.Get("Allow"); !strings.Contains(allow, "GET") || !strings.Contains(allow, "POST") {
		t.Fatalf("Allow header %q", allow)
	}
	res.Body.Close()
}

// TestSubscriptionsRequireAuthorization: no token, no surface.
func TestSubscriptionsRequireAuthorization(t *testing.T) {
	api := &API{Catalog: mustOpenCatalog(t, t.TempDir()), Access: permissiveAccess{}, Prefix: "/xray/v1/"}
	srv := httptest.NewServer(api)
	defer srv.Close()
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		req, _ := http.NewRequest(method, srv.URL+"/xray/v1/subscriptions", strings.NewReader("{}"))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 403 {
			t.Fatalf("%s without token: status %d, want 403", method, res.StatusCode)
		}
		res.Body.Close()
	}
}
