package agent

import (
	"context"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type independentSlowStage struct{ fakeUpgradeObs }

func (*independentSlowStage) Stage(_ context.Context, w http.ResponseWriter, _ *http.Request) {
	time.Sleep(13 * time.Second)
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"result":"staged"}`))
}
func (*independentSlowStage) Activate(context.Context, http.ResponseWriter, *http.Request) {}
func (*independentSlowStage) Rollback(context.Context, http.ResponseWriter, *http.Request) {}
func TestIndependentStageRetainsBoundedLongOperationDeadline(t *testing.T) {
	h := NewHandler(nil)
	h.EnableUpgrade(&independentSlowStage{})
	h.EnableUpgradeAccess(upgradeTestAccess{grant: identity.ManageUpdates})
	server := httptest.NewUnstartedServer(http.HandlerFunc(h.serveUpgradeStage))
	server.Config.WriteTimeout = 12 * time.Second
	server.Start()
	defer server.Close()
	req, _ := http.NewRequest("POST", server.URL, strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer synthetic-authorized-fixture")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("bounded stage response lost: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status%d", resp.StatusCode)
	}
}
