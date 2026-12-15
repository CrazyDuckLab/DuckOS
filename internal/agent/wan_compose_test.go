package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/vault"
)

type fakeVaultSecretStore struct {
	refs     map[string]vault.Reference
	resolved map[string][]byte
}

func (f *fakeVaultSecretStore) Put(id, purpose string, plaintext []byte) (vault.Reference, error) {
	ref := vault.Reference{ID: id, Revision: "r1", Purpose: purpose, KeyID: "k1"}
	f.refs[id] = ref
	f.resolved[ref.ID+"@"+ref.Revision] = plaintext
	return ref, nil
}

func (f *fakeVaultSecretStore) Resolver() *VaultResolver { return &VaultResolver{Lifecycle: nil} }

// The resolver path is exercised end-to-end in integration; here we
// verify the reference encoding contract, which is what separates the
// provider store from plaintext.
func TestMarshalPasswordRefRoundTrip(t *testing.T) {
	ref, err := MarshalPasswordRef(vault.Reference{ID: "wan-up1", Revision: "r1", Purpose: "wan/pppoe", KeyID: "k1"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(ref, "hunter2") || !strings.Contains(ref, "wan-up1") {
		t.Fatalf("reference encoding lost identity or leaked: %s", ref)
	}
	var back vault.Reference
	if err := json.Unmarshal([]byte(ref), &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.ID != "wan-up1" || back.Purpose != "wan/pppoe" {
		t.Fatalf("round trip mismatch: %+v", back)
	}
}

func TestResolveAllRejectsNonReference(t *testing.T) {
	publisher := &PPPSecretsPublisher{Store: &fakeVaultSecretStore{refs: map[string]vault.Reference{}, resolved: map[string][]byte{}}}
	_, err := publisher.ResolveAll(context.Background(), []network.PPPSecretRequest{{ID: "up1", Username: "u", PasswordRef: "plaintext-password"}})
	if err == nil || !strings.Contains(err.Error(), "not a vault reference") {
		t.Fatalf("plaintext-style refs must be refused, got %v", err)
	}
}
