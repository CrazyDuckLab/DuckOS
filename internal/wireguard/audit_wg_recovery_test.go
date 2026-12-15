package wireguard

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
)

type failedConfigWrite struct{ *fakeFilesystem }

func (failedConfigWrite) WriteAtomic(context.Context, string, uint32, []byte) error {
	return errors.New("injected config write failure after link up")
}

func TestAuditWGPartialApplyRetainsRecovery(t *testing.T) {
	api, _, runner, fs := newAPI(t)
	api.Adapter.Files = failedConfigWrite{fs}
	server, _ := validServerFixture()
	if err := api.upsertServer(context.Background(), server); err == nil {
		t.Fatal("expected injected write failure")
	}
	_, pending, err := api.Intents.LoadIntent()
	if err != nil {
		t.Fatal(err)
	}
	if runner.link && !pending {
		t.Fatal("interface survived a partial apply and the recovery intent was erased")
	}
}

func TestAuditWGSecondIntentPreservesFirst(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cat, err := OpenFileCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	server, _ := validServerFixture()
	if err := cat.StageIntent(IntentUpsertServer, nil, server); err != nil {
		t.Fatal(err)
	}
	secondErr := cat.StageIntent(IntentRemoveServer, server, map[string]string{"id": server.ID})
	first, ok, err := cat.LoadIntent()
	if err != nil {
		t.Fatal(err)
	}
	if secondErr == nil || !ok || first.Op != IntentUpsertServer {
		t.Fatalf("second stage=%v, pending=%t, surviving op=%s", secondErr, ok, first.Op)
	}
}

func TestAuditWGUncertainCommitKeepsRecoveryEvidence(t *testing.T) {
	ctx := context.Background()
	api, _, runner, _ := newAPI(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cat, err := OpenFileCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	api.Catalog, api.Adapter.Catalog, api.Intents = cat, cat, cat
	server, _ := validServerFixture()
	oldWrite := catalogWrite
	t.Cleanup(func() { catalogWrite = oldWrite })
	catalogWrite = func(path string, data []byte, limit int) error {
		if err := privatefile.Write(path, data, limit); err != nil {
			return err
		}
		// A successful rename can survive even if directory fsync reports an error.
		return persist.ErrUncertain
	}
	if err := api.upsertServer(ctx, server); !errors.Is(err, persist.ErrUncertain) {
		t.Fatalf("expected uncertain outcome, got %v", err)
	}
	reopened, err := OpenFileCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, readErr := reopened.Server(ctx, server.ID)
	_, pending, err := reopened.LoadIntent()
	if err != nil {
		t.Fatal(err)
	}
	if readErr == nil && !runner.link && !pending {
		t.Fatal("new catalog survived, link was removed, and recovery intent was cleared")
	}
}

func TestAuditWGRecoverRemovedServerWithPeers(t *testing.T) {
	ctx := context.Background()
	api, cat, runner, _ := newAPI(t)
	server, _ := validServerFixture()
	_, pub, err := GenerateServerKey()
	if err != nil {
		t.Fatal(err)
	}
	peer := validPeerFixture(server.ID, pub)
	if err := api.Intents.StageIntent(IntentRemoveServer, removedServerState{Server: server, Peers: []Peer{peer}}, map[string]string{"id": server.ID}); err != nil {
		t.Fatal(err)
	}
	// Catalog removal already reached disk before the process stopped.
	if err := api.RecoverPendingIntents(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if _, err := cat.Server(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	if !runner.peers[pub] {
		t.Fatal("peer was not restored to the runtime")
	}
}
