package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// hotelRecordingEngine counts how often the Engine hotel proxy was
// reached, split by verb, so refusals are provable as pre-proxy
// admissions (CA-013).
type hotelRecordingEngine struct {
	testEngine
	mutationCalls int
	readCalls     int
}

func (e *hotelRecordingEngine) HotelProxy(_ context.Context, method, _ string, _ string, _ io.Reader) (int, []byte, string, error) {
	if method == http.MethodGet || method == http.MethodHead {
		e.readCalls++
	} else {
		e.mutationCalls++
	}
	return http.StatusOK, []byte(`{"version":1}`), "application/json", nil
}

// TestHotelGuestOperationsReachReception pins the CA-013 admission
// contract: the external gate mirrors the Agent's hotel contract —
// reads are Observe-gated, guest mutations are ManageGuests-gated —
// so Reception reaches exactly the guest operations its role allows,
// gains no network/system authority, and staff roles keep the
// pre-existing access.
func TestHotelGuestOperationsReachReception(t *testing.T) {
	h := handler(t, &hotelRecordingEngine{})
	engine := h.engine.(*hotelRecordingEngine)
	idDir := t.TempDir()
	if err := os.Chmod(idDir, 0o700); err != nil {
		t.Fatal(err)
	}
	identities, err := identity.Open(idDir)
	if err != nil {
		t.Fatal(err)
	}
	defer identities.Close()
	h.EnableIdentity(identities)

	if _, err := identities.Enroll("owner", "Synthetic audit password 2026!"); err != nil {
		t.Fatal(err)
	}
	ownerToken, _, err := identities.Login("owner", "Synthetic audit password 2026!", "")
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{"owner": ownerToken}
	for _, role := range []struct {
		name string
		role identity.Role
	}{
		{"netadmin", identity.NetworkAdmin},
		{"helpdesk", identity.Helpdesk},
		{"reception", identity.Reception},
		{"readonly", identity.ReadOnly},
	} {
		if _, err := identities.CreateUser(ownerToken, role.name, "Synthetic audit password 2026!", role.role); err != nil {
			t.Fatalf("create %s: %v", role.name, err)
		}
		token, _, err := identities.Login(role.name, "Synthetic audit password 2026!", "")
		if err != nil {
			t.Fatalf("login %s: %v", role.name, err)
		}
		tokens[role.name] = token
	}

	request := func(method, path, token string) *httptest.ResponseRecorder {
		var body io.Reader
		if method != http.MethodGet {
			body = strings.NewReader(`{}`)
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, body)
		r.Host = "127.0.0.1:8080"
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// Guest mutations (check-in / check-out / session lifecycle) are
	// admitted for exactly the roles holding ManageGuests: Owner,
	// NetworkAdmin and Reception. The gate refuses the others before
	// the Engine proxy runs.
	for _, action := range []string{"check-in", "check-out", "sessions"} {
		path := "/api/v1/hotel/rooms/room-1/" + action
		for role, token := range tokens {
			want := http.StatusUnauthorized
			switch role {
			case "owner", "netadmin", "reception":
				want = http.StatusOK
			}
			if got := request(http.MethodPost, path, token).Code; got != want {
				t.Fatalf("POST %s as %s: status %d want %d", path, role, got, want)
			}
		}
		if got := request(http.MethodPost, path, "").Code; got != http.StatusUnauthorized {
			t.Fatalf("POST %s anonymous: status %d want 401", path, got)
		}
		if got := request(http.MethodPost, path, "not-a-valid-session").Code; got != http.StatusUnauthorized {
			t.Fatalf("POST %s with invalid session: status %d want 401", path, got)
		}
	}

	// Reception gains no network/system authority: a network
	// configuration mutation stays refused for the reception session
	// (the config surface answers 403 for an insufficient role).
	if got := request(http.MethodPost, "/api/v1/config/apply", tokens["reception"]).Code; got != http.StatusForbidden {
		t.Fatalf("config apply as reception: status %d want 403 (no privilege expansion)", got)
	}

	// Reads stay Observe-gated: staff roles read the hotel state,
	// Reception (no Observe in the role model) does not.
	for role, token := range tokens {
		want := http.StatusOK
		if role == "reception" {
			want = http.StatusUnauthorized
		}
		if got := request(http.MethodGet, "/api/v1/hotel", token).Code; got != want {
			t.Fatalf("GET /api/v1/hotel as %s: status %d want %d", role, got, want)
		}
	}

	// The proxy was reached only by admitted callers.
	if engine.mutationCalls != 9 { // 3 actions x {owner, netadmin, reception}
		t.Fatalf("mutation proxy calls %d, want 9", engine.mutationCalls)
	}
	if engine.readCalls != 4 { // owner, netadmin, helpdesk, readonly
		t.Fatalf("read proxy calls %d, want 4", engine.readCalls)
	}
}
