package wireguard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
)

// F1 regressions: the durable intent journal rides every WireGuard
// mutation. The kernel effect and the durable commit are bridged by a
// staged before-state; a rejected durable commit undoes the kernel,
// and the recovery path completes an interrupted mutation at the next
// start.

// failCommitCatalog wraps the fake catalog so the durable commit for a
// record id fails after the kernel effect already succeeded.
type failCommitCatalog struct {
	*fakeCatalog
	failOn map[string]bool
}

func (c *failCommitCatalog) UpsertServer(ctx context.Context, server Server) error {
	if c.failOn[server.ID] {
		return errors.New("synthetic durable commit failure")
	}
	return c.fakeCatalog.UpsertServer(ctx, server)
}

func TestWireguardMutationRequiresIntentJournal(t *testing.T) {
	a, _, _, _ := newAPI(t)
	a.Intents = nil
	server, _ := validServerFixture()
	body, _ := json.Marshal(server)
	req := httptest.NewRequest(http.MethodPost, "/wireguard/v1/servers", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer fake")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, req)
	if w.Code != 503 {
		t.Fatalf("a mutation without a wired intent journal must fail closed, got %d: %s", w.Code, w.Body.String())
	}
}

func TestWireguardStagedIntentClearedOnCleanCommit(t *testing.T) {
	a, cat, runner, _ := newAPI(t)
	server, _ := validServerFixture()
	body, _ := json.Marshal(server)
	req := httptest.NewRequest(http.MethodPost, "/wireguard/v1/servers", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer fake")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, req)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	j := a.Intents.(*fakeIntentJournal)
	if j.staged != nil {
		t.Fatal("a durable success must clear the staged intent")
	}
	if j.stageCalls != 1 {
		t.Fatalf("the mutation must stage exactly one intent, got %d", j.stageCalls)
	}
	if !runner.link {
		t.Fatal("the kernel effect must have brought the interface up")
	}
	if _, ok := cat.servers[server.ID]; !ok {
		t.Fatal("the durable record must be committed")
	}
}

func TestWireguardKernelUndoOnDurableCommitFailure(t *testing.T) {
	a, cat, runner, _ := newAPI(t)
	a.Catalog = &failCommitCatalog{fakeCatalog: cat, failOn: map[string]bool{"srv-undo": true}}
	server, _ := validServerFixture()
	server.ID = "srv-undo"
	body, _ := json.Marshal(server)
	req := httptest.NewRequest(http.MethodPost, "/wireguard/v1/servers", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer fake")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, req)
	if w.Code == 201 {
		t.Fatal("the rejected durable commit must not surface as success")
	}
	// The kernel was UNDONE: the interface the apply brought up is gone
	// again, and the durable catalog never claimed the record.
	if runner.link {
		t.Fatal("the kernel undo did not remove the applied interface")
	}
	if _, ok := cat.servers["srv-undo"]; ok {
		t.Fatal("the catalog must not carry a record whose commit was rejected")
	}
	// The intent was cleared: the undo succeeded, no recovery witness
	// is needed.
	if j := a.Intents.(*fakeIntentJournal); j.staged != nil {
		t.Fatal("a completed undo must clear the staged intent")
	}
}

func TestWireguardRecoveryCompletesStagedIntent(t *testing.T) {
	a, cat, _, _ := newAPI(t)
	server, _ := validServerFixture()
	// Simulate the crash witness: an upsert whose before-state was
	// "absent" died after the kernel effect, before the durable commit.
	j := a.Intents.(*fakeIntentJournal)
	j.staged = &PendingIntent{Op: IntentUpsertServer, Next: mustJSON(server)}
	if err := a.RecoverPendingIntents(context.Background()); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	if j.staged != nil {
		t.Fatal("a completed recovery must clear the intent")
	}
	if _, ok := cat.servers[server.ID]; ok {
		t.Fatal("recovery must restore the before-state (the server was absent before the interrupted apply)")
	}
}

func TestWireguardRecoveryRestoresRemovedServer(t *testing.T) {
	a, cat, _, _ := newAPI(t)
	server, _ := validServerFixture()
	if err := cat.UpsertServer(context.Background(), server); err != nil {
		t.Fatal(err)
	}
	j := a.Intents.(*fakeIntentJournal)
	j.staged = &PendingIntent{
		Op:     IntentRemoveServer,
		Before: mustJSON(removedServerState{Server: server}),
		Next:   mustJSON(map[string]string{"id": server.ID, "interface": server.Interface}),
	}
	if err := a.RecoverPendingIntents(context.Background()); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	if _, ok := cat.servers[server.ID]; !ok {
		t.Fatal("recovery must restore the removed server to the catalog")
	}
}

// ClearIntent seam coverage: an unconfirmed parent-directory sync after
// the removal is an uncertain outcome surfaced to the caller, not a
// fake clean; a successful clear re-opens cleanly.
func TestWireguardClearIntentUncertainWhenDirSyncUnconfirmed(t *testing.T) {
	dir := t.TempDir()
	cat, err := OpenFileCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func(orig func(string) error) { clearDirSync = orig }(clearDirSync)
	if err := cat.StageIntent(IntentUpsertPeer, nil, map[string]string{"id": "p"}); err != nil {
		t.Fatal(err)
	}
	clearDirSync = func(string) error { return errors.New("injected dirsync failure") }
	if err := cat.ClearIntent(); !errors.Is(err, persist.ErrUncertain) {
		t.Fatalf("unconfirmed clear must surface persist.ErrUncertain, got %v", err)
	}
	clearDirSync = privatefile.SyncDirectory
	if err := cat.ClearIntent(); err != nil {
		t.Fatalf("clear after fault removed: %v", err)
	}
	if _, pending, err := cat.LoadIntent(); err != nil || pending {
		t.Fatalf("a successful clear must leave no pending intent: pending=%t err=%v", pending, err)
	}
}
