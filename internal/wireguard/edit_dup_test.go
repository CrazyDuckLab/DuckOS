// edit_dup_test.go: the peer edit duplicate refusal (live witness: the
// dashboard's peer edit re-submits the peer's own key and the merged
// server validate refused it as a duplicate).
package wireguard

import "testing"

func TestEditedPeerOwnKeyIsNotDuplicate(t *testing.T) {
	peer := Peer{
		ID:         "29d99995646a492598bdd8bc52ed3e2d",
		ServerID:   "f2239e54f13b002363a3297d61bf6df3",
		Name:       "ui-action-peer",
		PublicKey:  "A7BiduU3Y3/tklL6l5MUrosc8ou6/vuMqlQjdn0Fwqo=",
		AllowedIPs: []string{"10.99.0.99/32"},
		Intent:     IntentCustom,
		Enabled:    true,
	}
	other := Peer{
		ID:         "6b90ff3b3c09b4870fddcf85a7505035",
		ServerID:   "f2239e54f13b002363a3297d61bf6df3",
		Name:       "a-peer",
		PublicKey:  "o4QbWbfPJ0A9KhNdt0jHOdcoVQt7uvVumf/j7YvNmTM=",
		AllowedIPs: []string{"10.99.0.1/32"},
		Intent:     IntentCustom,
		Enabled:    true,
	}
	// The merged set at edit: the OTHER peers + the UPDATED record.
	merged := Server{
		ID:            "f2239e54f13b002363a3297d61bf6df3",
		Name:          "b-site-wireguard",
		Interface:     "wg0",
		ListenPort:    51820,
		Addresses:     []string{"10.99.0.2/24"},
		PrivateKeyRef: KeyRef{VaultID: "v", Revision: "r", KeyID: "k"},
		PublicKey:     "C+T9hdWmAvRJvOZtix7UuMxqSxtUQkR9j7UiRsFzF1A=",
		Peers:         []Peer{other, peer},
	}
	if err := merged.Validate(); err != nil {
		t.Fatalf("the merged set with the edited peer's own key must validate: %v", err)
	}
	renamed := peer
	renamed.Name = "ui-action-peer-renamed"
	merged.Peers = []Peer{other, renamed}
	if err := merged.Validate(); err != nil {
		t.Fatalf("the renamed peer must validate: %v", err)
	}
	// A genuine duplicate (two DIFFERENT ids, same key) still refused.
	dup := peer
	dup.ID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	merged.Peers = []Peer{other, peer, dup}
	if err := merged.Validate(); err == nil {
		t.Fatal("a genuine duplicate key must still be refused")
	}
}
