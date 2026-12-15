package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// upgradeRecordingEngine counts how often each upgrade mutator was
// reached, so refusals are provable as pre-mutator admissions
// (CA-004: the role check must happen before the operation runs).
type upgradeRecordingEngine struct {
	testEngine
	stageCalls    int
	activateCalls int
	rollbackCalls int
}

func (e *upgradeRecordingEngine) UpgradeStage(context.Context, string, []byte) ([]byte, error) {
	e.stageCalls++
	return []byte(`{"version":1,"result":"staged"}`), nil
}

func (e *upgradeRecordingEngine) UpgradeActivate(context.Context, string, []byte) ([]byte, error) {
	e.activateCalls++
	return []byte(`{"version":1,"result":"activated"}`), nil
}

func (e *upgradeRecordingEngine) UpgradeRollback(context.Context, string, []byte) ([]byte, error) {
	e.rollbackCalls++
	return []byte(`{"version":1,"result":"rolled-back"}`), nil
}

// TestUpgradeMutationsRequireManageUpdates pins the CA-004 admission
// contract: OTA mutations require updates.write (ManageUpdates), not
// network.write. Owner is admitted; every other role — including the
// NetworkAdmin that the legacy gate wrongly admitted — and the
// anonymous caller are refused before the Engine mutator is invoked
// (the public gate answers 401 for every authorization failure, its
// standing convention). The GET status stays read-only.
func TestUpgradeMutationsRequireManageUpdates(t *testing.T) {
	h := handler(t, &upgradeRecordingEngine{})
	engine := h.engine.(*upgradeRecordingEngine)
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

	request := func(path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080"+path, strings.NewReader(`{}`))
		r.Host = "127.0.0.1:8080"
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	for _, path := range []string{"/api/v1/upgrade/stage", "/api/v1/upgrade/activate", "/api/v1/upgrade/rollback"} {
		for role, token := range tokens {
			want := http.StatusUnauthorized
			if role == "owner" {
				want = http.StatusOK
			}
			if got := request(path, token).Code; got != want {
				t.Fatalf("%s as %s: status %d want %d", path, role, got, want)
			}
		}
		if got := request(path, "").Code; got != http.StatusUnauthorized {
			t.Fatalf("%s anonymous: status %d want 401", path, got)
		}
	}

	// The mutator was reached exactly once per verb (owner only):
	// every refusal happened before the operation.
	if engine.stageCalls != 1 || engine.activateCalls != 1 || engine.rollbackCalls != 1 {
		t.Fatalf("mutator call counts stage=%d activate=%d rollback=%d, want 1/1/1",
			engine.stageCalls, engine.activateCalls, engine.rollbackCalls)
	}

	// The read-only status stays available to an observer role.
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/v1/upgrade", nil)
	r.Header.Set("Authorization", "Bearer "+tokens["readonly"])
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("upgrade status as read-only: status %d body %s", w.Code, w.Body.String())
	}
}
