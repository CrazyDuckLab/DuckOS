package wireguard

import (
	"context"
	"errors"
	"testing"
)

type auditFailRemoveFile struct{ *fakeFilesystem }

func (auditFailRemoveFile) Remove(context.Context, string) error {
	return errors.New("injected config removal failure after interface removal")
}

func TestAuditWGPartialServerRemovalKeepsRecovery(t *testing.T) {
	ctx := context.Background()
	api, cat, runner, fs := newAPI(t)
	server, _ := validServerFixture()
	if err := api.upsertServer(ctx, server); err != nil {
		t.Fatal(err)
	}
	if !runner.link {
		t.Fatal("fixture never brought link up")
	}
	api.Adapter.Files = auditFailRemoveFile{fs}
	if err := api.removeServer(ctx, server.ID); err == nil {
		t.Fatal("expected injected removal error")
	}
	_, pending, err := api.Intents.LoadIntent()
	if err != nil {
		t.Fatal(err)
	}
	_, recordErr := cat.Server(ctx, server.ID)
	if recordErr == nil && !runner.link && !pending {
		t.Fatal("catalog still contains the server, link was deleted, and recovery intent was erased")
	}
}
