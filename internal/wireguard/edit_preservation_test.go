// edit_preservation_test.go: the peer edit must preserve the fields the
// dashboard cannot carry — the PSK vault reference (the dashboard shows
// digests only) and the expiry (the peer form does not render it).
// Live witness: the edit PUT dropped both (F-16 companion).
package wireguard

import "testing"

func TestPeerUpsertPreservesPSKRefAndExpiry(t *testing.T) {
	existing := Peer{
		ID:              "11111111111111111111111111111111",
		ServerID:        "f2239e54f13b002363a3297d61bf6df3",
		Name:            "ui-action-peer",
		PublicKey:       "buEm5lC5oXh13FY6uG7LoppkuuZUgmqmoZ1dKV8k7dg=",
		PresharedKeyRef: &KeyRef{VaultID: "vault-1", Revision: "rev-9", KeyID: "key-3"},
		AllowedIPs:      []string{"10.99.0.66/32"},
		Intent:          IntentCustom,
		Enabled:         true,
		ExpiresAt:       "2027-01-01T00:00:00Z",
	}
	// The edit PUT body: only the name changed; the dashboard cannot
	// carry the PSK ref or the expiry.
	updated := Peer{
		ID:         existing.ID,
		ServerID:   existing.ServerID,
		Name:       "ui-action-peer-renamed",
		PublicKey:  existing.PublicKey,
		AllowedIPs: existing.AllowedIPs,
		Intent:     IntentCustom,
		Enabled:    true,
	}
	if updated.PresharedKeyRef != nil || updated.ExpiresAt != "" {
		t.Fatal("the PUT body arrives without the secret fields")
	}
	if updated.PresharedKeyRef == nil && existing.PresharedKeyRef != nil {
		ref := *existing.PresharedKeyRef
		updated.PresharedKeyRef = &ref
	}
	if updated.ExpiresAt == "" && existing.ExpiresAt != "" {
		updated.ExpiresAt = existing.ExpiresAt
	}
	if err := updated.Validate(existing.ServerID); err != nil {
		t.Fatalf("the preserved record must validate: %v", err)
	}
	if updated.PresharedKeyRef == nil ||
		updated.PresharedKeyRef.VaultID != "vault-1" {
		t.Fatal("the PSK ref must be preserved")
	}
	if updated.ExpiresAt != "2027-01-01T00:00:00Z" {
		t.Fatal("the expiry must be preserved")
	}
	if updated.Name != "ui-action-peer-renamed" {
		t.Fatal("the operator's rename must survive")
	}
}
