// intent_preflight_test.go: the staged-intent brick (F-16 live witness
// on duck-lab-a). A preflight refusal — duplicate peer key, missing
// server, failing key resolve — happens BEFORE any kernel effect, but
// the orchestrator kept the staged intent anyway: every later mutation
// was refused with ErrIntentPending ("an earlier intent is still
// pending") until the next agent restart, and a delete of a peer
// carrying the refused key returned 503. The interruption-point
// contract pinned here:
//
//	preflight refusal  -> journal CLEARED (the op provably never started)
//	kernel-phase error -> journal KEPT (partial effect = recovery evidence)
//	clear failure      -> surfaced honestly (the boot recovery resolves it)
package wireguard

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

// preflightAPI wires the production launcher path (Typer set) over the
// fake catalog so upsertPeer/removePeer exercise ApplyServerLauncher's
// preflight boundary exactly as on the VMs.
func preflightAPI(t *testing.T) (*API, *fakeCatalog, *fakeTyper, *fakeIntentJournal) {
	t.Helper()
	api, cat, _, _ := newAPI(t)
	typer := &fakeTyper{}
	api.Adapter.Typer = typer
	journal := api.Intents.(*fakeIntentJournal)
	return api, cat, typer, journal
}

// realKey generates a syntactically valid 32-byte base64 public key —
// Peer.Validate refuses fake strings before the merge ever runs.
func realKey(t *testing.T) string {
	t.Helper()
	_, pub, err := GenerateServerKey()
	if err != nil {
		t.Fatalf("GenerateServerKey: %v", err)
	}
	return pub
}

// stagedPeer builds a peer whose key collides with the committed one —
// the exact F-16 witness shape (two peers, one key, one server).
func stagedPeer(serverID, id, key string) Peer {
	return Peer{
		ID:         id,
		ServerID:   serverID,
		Name:       "ui-action-f16",
		PublicKey:  key,
		AllowedIPs: []string{"10.99.0.99/32"},
		Intent:     IntentCustom,
		Enabled:    true,
	}
}

// TestPreflightRefusalClearsStagedIntent: the duplicate-key refusal
// inside ApplyServerLauncher.Validate happens before LinkAdd — the
// kernel is untouched, so the staged intent must NOT survive it.
func TestPreflightRefusalClearsStagedIntent(t *testing.T) {
	api, cat, typer, journal := preflightAPI(t)
	committedKey, freshKey := realKey(t), realKey(t)
	server, priv := validServerFixture()
	if err := cat.UpsertServer(context.Background(), server); err != nil {
		t.Fatal(err)
	}
	committed := validPeerFixture(server.ID, committedKey)
	if err := cat.UpsertPeer(context.Background(), committed); err != nil {
		t.Fatal(err)
	}
	api.Adapter.Resolver = staticResolver{key: priv}
	refused := stagedPeer(server.ID, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", committedKey)
	err := api.upsertPeer(context.Background(), refused)
	if err == nil || !strings.Contains(err.Error(), "duplicate peer public key") {
		t.Fatalf("expected the duplicate-key refusal verbatim, got: %v", err)
	}
	if journal.staged != nil {
		t.Fatalf("a preflight refusal must clear the staged intent; journal still holds op=%s", journal.staged.Op)
	}
	if len(typer.linkAdd) != 0 {
		t.Fatalf("the refusal must have no kernel effect, linkAdd=%v", typer.linkAdd)
	}
	// The surface must be immediately usable: a well-formed mutation
	// goes through without ErrIntentPending.
	fresh := stagedPeer(server.ID, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", freshKey)
	if err := api.upsertPeer(context.Background(), fresh); err != nil {
		t.Fatalf("the surface is bricked after a preflight refusal: %v", err)
	}
}

// TestKernelPhaseFailureKeepsStagedIntent: SetConf fails after the link
// and addresses landed — a partial effect — so the intent stays as the
// recovery witness for the boot reconcile.
func TestKernelPhaseFailureKeepsStagedIntent(t *testing.T) {
	api, cat, typer, journal := preflightAPI(t)
	kernelKey := realKey(t)
	server, priv := validServerFixture()
	if err := cat.UpsertServer(context.Background(), server); err != nil {
		t.Fatal(err)
	}
	api.Adapter.Resolver = staticResolver{key: priv}
	typer.setConfErr = errors.New("launcher refused the setconf")
	peer := stagedPeer(server.ID, "cccccccccccccccccccccccccccccccc", kernelKey)
	err := api.upsertPeer(context.Background(), peer)
	if err == nil || !strings.Contains(err.Error(), "launcher refused the setconf") {
		t.Fatalf("expected the kernel-phase failure verbatim, got: %v", err)
	}
	if journal.staged == nil || journal.staged.Op != IntentUpsertPeer {
		t.Fatalf("a partial kernel effect must keep the recovery intent, staged=%v", journal.staged)
	}
	if len(typer.linkAdd) == 0 {
		t.Fatal("the kernel effect must have happened before the failure")
	}
}

// TestPreflightClearFailureSurfaces: a failed clear must not fake a
// clean journal — the error carries both the refusal and the clear
// failure and the intent stays for the boot recovery.
func TestPreflightClearFailureSurfaces(t *testing.T) {
	api, cat, _, journal := preflightAPI(t)
	committedKey := realKey(t)
	server, priv := validServerFixture()
	if err := cat.UpsertServer(context.Background(), server); err != nil {
		t.Fatal(err)
	}
	committed := validPeerFixture(server.ID, committedKey)
	if err := cat.UpsertPeer(context.Background(), committed); err != nil {
		t.Fatal(err)
	}
	api.Adapter.Resolver = staticResolver{key: priv}
	journal.clearErr = errors.New("injected clear failure")
	refused := stagedPeer(server.ID, "dddddddddddddddddddddddddddddddd", committedKey)
	err := api.upsertPeer(context.Background(), refused)
	if err == nil || !strings.Contains(err.Error(), "duplicate peer public key") {
		t.Fatalf("expected the refusal verbatim, got: %v", err)
	}
	if !strings.Contains(err.Error(), "intent clear failed") {
		t.Fatalf("the clear failure must surface, got: %v", err)
	}
	if journal.staged == nil {
		t.Fatal("the intent must stay staged when the clear fails (boot recovery resolves it)")
	}
}

// TestRemovePeerPreflightRefusalClearsStagedIntent: a peer removal whose
// parent server is gone refuses in the adapter's server lookup — before
// any kernel effect — so the staged remove intent must clear.
func TestRemovePeerPreflightRefusalClearsStagedIntent(t *testing.T) {
	api, cat, _, journal := preflightAPI(t)
	orphanKey := realKey(t)
	_, priv := validServerFixture()
	api.Adapter.Resolver = staticResolver{key: priv}
	// The peer record exists but its server was already removed: the
	// kernel remove provably cannot start.
	orphan := stagedPeer("missing-server", "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", orphanKey)
	if err := cat.UpsertPeer(context.Background(), orphan); err != nil {
		t.Fatal(err)
	}
	err := api.removePeer(context.Background(), orphan.ID)
	if err == nil || !strings.Contains(err.Error(), "server for peer remove") {
		t.Fatalf("expected the server-lookup refusal, got: %v", err)
	}
	if journal.staged != nil {
		t.Fatalf("a preflight refusal on remove must clear the intent; op=%s", journal.staged.Op)
	}
}

// TestServerPreflightResolveRefusalClearsStagedIntent: a server apply
// whose private key cannot be resolved refuses before LinkAdd — the
// staged server intent must clear.
func TestServerPreflightResolveRefusalClearsStagedIntent(t *testing.T) {
	api, cat, typer, journal := preflightAPI(t)
	server, _ := validServerFixture()
	if err := cat.UpsertServer(context.Background(), server); err != nil {
		t.Fatal(err)
	}
	api.Adapter.Resolver = failingResolver{}
	err := api.upsertServer(context.Background(), server)
	if err == nil || !strings.Contains(err.Error(), "wireguard private key") {
		t.Fatalf("expected the key-resolve refusal, got: %v", err)
	}
	if journal.staged != nil {
		t.Fatalf("a preflight refusal must clear the server intent; op=%s", journal.staged.Op)
	}
	if len(typer.linkAdd) != 0 {
		t.Fatalf("no kernel effect may happen, linkAdd=%v", typer.linkAdd)
	}
}

// TestPreflightWrapperPreservesMessage: the sentinel wrap must not
// rewrite the operator-facing refusal text (the dialog surfaces it
// verbatim; the journal grep and the e2e wire log match on it).
func TestPreflightWrapperPreservesMessage(t *testing.T) {
	original := errors.New("duplicate peer public key")
	wrapped := preflight(original)
	if wrapped.Error() != original.Error() {
		t.Fatalf("the wrap changed the message: %q -> %q", original.Error(), wrapped.Error())
	}
	if !errors.Is(wrapped, errPreflightRefusal) {
		t.Fatal("the sentinel must ride the errors.Is chain")
	}
	if !errors.Is(wrapped, original) {
		t.Fatal("the original error must stay on the chain")
	}
}

type failingResolver struct{}

func (failingResolver) Resolve(context.Context, KeyRef) ([]byte, error) {
	return nil, errors.New("vault unavailable in test")
}

// TestBootRecoveryClearsRefusedCreateIntent: the exact F-16 live
// witness. A create was staged, its apply refused in preflight (the
// pre-sentinel era kept the intent), and the operator restarted the
// agent: the boot recovery must complete the create-intent (the peer
// was never committed — absence IS the target state), clear the
// journal, and enable the WG service. Before this fix the recovery
// failed on Catalog.RemovePeer's "peer not found", the startup
// reconciliation refused, and the intent outlived reboots.
func TestBootRecoveryClearsRefusedCreateIntent(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cat, err := OpenFileCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	api, _, _, _ := newAPI(t)
	api.Catalog, api.Adapter.Catalog, api.Intents = cat, cat, cat
	server, priv := validServerFixture()
	if err := cat.UpsertServer(ctx, server); err != nil {
		t.Fatal(err)
	}
	api.Adapter.Resolver = staticResolver{key: priv}
	// The refused create: staged, never applied, never committed.
	refused := stagedPeer(server.ID, "ffffffffffffffffffffffffffffffff", realKey(t))
	if err := cat.StageIntent(IntentUpsertPeer, nil, refused); err != nil {
		t.Fatal(err)
	}
	if err := api.RecoverPendingIntents(ctx); err != nil {
		t.Fatalf("the boot recovery must converge for a never-committed create: %v", err)
	}
	if _, pending, err := cat.LoadIntent(); err != nil || pending {
		t.Fatalf("the intent must be cleared: pending=%t err=%v", pending, err)
	}
	if _, err := cat.Peer(ctx, refused.ID); !errors.Is(err, ErrPeerNotFound) {
		t.Fatalf("the refused peer must stay absent, got: %v", err)
	}
	// The surface is usable again: a real create goes through.
	fresh := stagedPeer(server.ID, "aaaaaaaaaaaaaaaaaaaaaaaaffffffff", realKey(t))
	if err := api.upsertPeer(ctx, fresh); err != nil {
		t.Fatalf("the WG surface must be usable after recovery: %v", err)
	}
}

// TestBootRecoveryClearsRefusedServerCreateIntent: the same
// absence-is-convergence contract for an interrupted server create.
func TestBootRecoveryClearsRefusedServerCreateIntent(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cat, err := OpenFileCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	api, _, _, _ := newAPI(t)
	api.Catalog, api.Adapter.Catalog, api.Intents = cat, cat, cat
	_, priv := validServerFixture()
	api.Adapter.Resolver = staticResolver{key: priv}
	server, _ := validServerFixture()
	server.ID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if err := cat.StageIntent(IntentUpsertServer, nil, server); err != nil {
		t.Fatal(err)
	}
	if err := api.RecoverPendingIntents(ctx); err != nil {
		t.Fatalf("the boot recovery must converge for a never-committed server create: %v", err)
	}
	if _, pending, err := cat.LoadIntent(); err != nil || pending {
		t.Fatalf("the intent must be cleared: pending=%t err=%v", pending, err)
	}
}
