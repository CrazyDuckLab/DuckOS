// recovery_missing_server_test.go: the create-interrupt recovery when
// the target server is absent on this host (live witness: an intent
// staged against a foreign server id bricked the whole WG surface —
// the undo kept failing on the server lookup and the intent stayed
// staged forever). The absent server PROVES no kernel effect: the
// recovery clears the intent safely. A catalog READ ERROR is UNKNOWN
// state: the undo fails and the intent stays staged.
package wireguard

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// fakeUndoCatalog answers Server() from a script.
type fakeUndoCatalog struct {
	serverErr error
}

func (f *fakeUndoCatalog) Server(ctx context.Context, id string) (Server, error) {
	if f.serverErr != nil {
		return Server{}, f.serverErr
	}
	return Server{}, ErrServerNotFound
}
func (f *fakeUndoCatalog) ListPeers(ctx context.Context, serverID string) ([]Peer, error) {
	return nil, nil
}

func TestRemovePeerForUndoToleratesMissingServer(t *testing.T) {
	// The genuine absence: the server record provably does not exist —
	// the original mutation had no kernel effect, the undo is nil.
	adapter := &KernelAdapter{Catalog: &fakeUndoCatalog{}}
	if err := adapter.RemovePeerForUndo(context.Background(),
		Peer{ID: "f54454442f624891997780a2099a92bf", ServerID: "f2239e54f13b002363a3297d61bf6df3"}); err != nil {
		t.Fatalf("the genuine absence must tolerate the undo: %v", err)
	}
}

func TestAuditUndoPreservesCatalogReadError(t *testing.T) {
	// A catalog READ failure is unknown state: the undo must fail (the
	// intent stays staged, recovery-required) — never a silent nil
	// that clears the intent over unverified kernel state.
	adapter := &KernelAdapter{Catalog: &fakeUndoCatalog{
		serverErr: errors.New("catalog read: permission denied"),
	}}
	err := adapter.RemovePeerForUndo(context.Background(),
		Peer{ID: "f54454442f624891997780a2099a92bf", ServerID: "f2239e54f13b002363a3297d61bf6df3"})
	if err == nil {
		t.Fatal("a catalog read error must fail the undo and keep the intent staged")
	}
	if !errors.Is(err, adapterCatalogReadFailure) && !strings.Contains(err.Error(), "catalog read") {
		t.Fatalf("the error must name the catalog read cause: %v", err)
	}
}
