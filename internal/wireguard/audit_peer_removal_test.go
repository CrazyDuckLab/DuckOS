package wireguard

import (
	"context"
	"testing"
)

func TestAuditWGPartialPeerRemovalKeepsIntent(t *testing.T) {
	ctx := context.Background()
	api, cat, runner, fs := newAPI(t)
	server, _ := validServerFixture()
	if err := api.upsertServer(ctx, server); err != nil {
		t.Fatal(err)
	}
	_, pub, err := GenerateServerKey()
	if err != nil {
		t.Fatal(err)
	}
	peer := validPeerFixture(server.ID, pub)
	if err := api.upsertPeer(ctx, peer); err != nil {
		t.Fatal(err)
	}
	if !runner.peers[peer.PublicKey] {
		t.Fatal("fixture never installed the peer")
	}

	api.Adapter.Files = failedConfigWrite{fs}
	if err := api.removePeer(ctx, peer.ID); err == nil {
		t.Fatal("expected config write failure")
	}
	if runner.peers[peer.PublicKey] {
		t.Fatal("test did not reach partial removal")
	}
	if _, err := cat.Peer(ctx, peer.ID); err != nil {
		t.Fatal(err)
	}
	pending, ok, err := api.Intents.LoadIntent()
	if err != nil || !ok || pending.Op != IntentRemovePeer {
		t.Fatalf("expected pending peer removal intent: pending=%+v present=%v err=%v", pending, ok, err)
	}
}
