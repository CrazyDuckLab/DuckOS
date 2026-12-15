package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
)

type slowStageObserver struct{ fakeUpgradeObs }

func (*slowStageObserver) Stage(_ context.Context, w http.ResponseWriter, _ *http.Request) {
	time.Sleep(80 * time.Millisecond)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"version":1,"result":"staged"}`))
}
func (*slowStageObserver) Activate(context.Context, http.ResponseWriter, *http.Request) {}
func (*slowStageObserver) Rollback(context.Context, http.ResponseWriter, *http.Request) {}

// The trusted IPC peer has passed admission; a full signed package can
// outlive lifecycle.Serve's short response budget. The stage operation gets
// its own bounded budget without changing any other Agent route.
func TestTrustedStageExtendsAgentResponseDeadline(t *testing.T) {
	h := NewHandler(nil)
	h.EnableUpgrade(&slowStageObserver{})
	h.EnableUpgradeAccess(upgradeTestAccess{grant: identity.ManageUpdates})
	server := httptest.NewUnstartedServer(http.HandlerFunc(h.serveUpgradeStage))
	server.Config.WriteTimeout = 15 * time.Millisecond
	server.Start()
	defer server.Close()
	req, _ := http.NewRequest("POST", server.URL, strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer forwarded-token")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("complete signed stage lost Agent response to short lifecycle deadline: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("HTTP %d", res.StatusCode)
	}
}
