package agent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

// recordingUpgradeMutator counts dispatches so the authorization gate
// is provable as pre-mutator (CA-004).
type recordingUpgradeMutator struct {
	stage    int
	activate int
	rollback int
}

func (m *recordingUpgradeMutator) Stage(context.Context, http.ResponseWriter, *http.Request) {
	m.stage++
}

func (m *recordingUpgradeMutator) Activate(context.Context, http.ResponseWriter, *http.Request) {
	m.activate++
}

func (m *recordingUpgradeMutator) Rollback(context.Context, http.ResponseWriter, *http.Request) {
	m.rollback++
}

// Status satisfies the UpgradeObserver half of the EnableUpgrade seam.
func (m *recordingUpgradeMutator) Status(context.Context) (UpgradeStatus, error) {
	return UpgradeStatus{Version: 1}, nil
}

// upgradeTestAccess grants exactly one permission.
type upgradeTestAccess struct {
	grant identity.Permission
}

func (a upgradeTestAccess) Authorize(_ string, p identity.Permission) (identity.User, error) {
	if p == a.grant {
		return identity.User{Username: "operator", Role: identity.Owner}, nil
	}
	return identity.User{}, errors.New("forbidden")
}

// TestUpgradeMutationsReauthorizeManageUpdatesAtAgent pins the
// agent-boundary half of CA-004: the IPC surface re-authorizes the
// forwarded operator identity against ManageUpdates before the
// mutator runs, refuses other permissions, and stays fail-closed
// without a wired authorizer or orchestrator.
func TestUpgradeMutationsReauthorizeManageUpdatesAtAgent(t *testing.T) {
	paths := []string{UpgradeStagePath, UpgradeActivatePath, UpgradeRollbackPath}
	counters := func(m *recordingUpgradeMutator, path string) *int {
		switch path {
		case UpgradeStagePath:
			return &m.stage
		case UpgradeActivatePath:
			return &m.activate
		default:
			return &m.rollback
		}
	}

	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			post := func(h *Handler, auth string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, "http://agent"+path, strings.NewReader(`{}`))
				if auth != "" {
					r.Header.Set("Authorization", "Bearer "+auth)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w
			}

			t.Run("manageUpdates grant reaches the mutator", func(t *testing.T) {
				mutator := &recordingUpgradeMutator{}
				h := NewHandler(nil)
				h.EnableUpgrade(mutator)
				h.EnableUpgradeAccess(upgradeTestAccess{grant: identity.ManageUpdates})
				if got := post(h, "forwarded-token").Code; got != http.StatusOK {
					t.Fatalf("status %d want 200", got)
				}
				if *counters(mutator, path) != 1 {
					t.Fatal("the mutator must have been reached exactly once")
				}
			})

			t.Run("network.write grant is refused before the mutator", func(t *testing.T) {
				mutator := &recordingUpgradeMutator{}
				h := NewHandler(nil)
				h.EnableUpgrade(mutator)
				h.EnableUpgradeAccess(upgradeTestAccess{grant: identity.ConfigureNetwork})
				if got := post(h, "forwarded-token").Code; got != http.StatusForbidden {
					t.Fatalf("status %d want 403", got)
				}
				if *counters(mutator, path) != 0 {
					t.Fatal("a refused identity must never reach the mutator")
				}
			})

			t.Run("missing identity is refused", func(t *testing.T) {
				mutator := &recordingUpgradeMutator{}
				h := NewHandler(nil)
				h.EnableUpgrade(mutator)
				h.EnableUpgradeAccess(upgradeTestAccess{grant: identity.ManageUpdates})
				if got := post(h, "").Code; got != http.StatusUnauthorized {
					t.Fatalf("status %d want 401", got)
				}
				if *counters(mutator, path) != 0 {
					t.Fatal("an anonymous caller must never reach the mutator")
				}
			})

			t.Run("unwired authorizer keeps the surface fail-closed", func(t *testing.T) {
				mutator := &recordingUpgradeMutator{}
				h := NewHandler(nil)
				h.EnableUpgrade(mutator)
				w := post(h, "forwarded-token")
				if w.Code != http.StatusServiceUnavailable {
					t.Fatalf("status %d want 503", w.Code)
				}
				if *counters(mutator, path) != 0 {
					t.Fatal("a fail-closed surface must never reach the mutator")
				}
			})

			t.Run("unwired orchestrator answers honestly", func(t *testing.T) {
				h := NewHandler(nil)
				h.EnableUpgradeAccess(upgradeTestAccess{grant: identity.ManageUpdates})
				w := post(h, "forwarded-token")
				if w.Code != http.StatusServiceUnavailable {
					t.Fatalf("status %d want 503", w.Code)
				}
				if !strings.Contains(w.Body.String(), "upgrade_unavailable") {
					t.Fatalf("body %q", w.Body.String())
				}
			})
		})
	}
}
