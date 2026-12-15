package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/safeapply"
	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// F3 wiring regression (Codex P2): EnableNetworkAccess must NOT depend
// on the optional QoS service. This fixture never wires QoS at all; an
// authorized network apply is admitted and a wrong identity is refused
// with zero effects.
func TestNetworkMutationsWorkWithoutQoSService(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s, err := state.Open(dir, json.RawMessage(`{"version":1}`), func(raw json.RawMessage) error { _, err := network.Decode(raw); return err })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	c, err := safeapply.Open(s, &syntheticNetworkAdapter{live: json.RawMessage(`{"version":1}`)})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := NewNetworkService(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { svc.Close() })
	readyStartup(t, svc)
	h := NewHandler(nil)
	h.EnableNetwork(svc)
	// Deliberately NO EnableQoS / EnableQoSAccess here.
	const assertionSecret = "no-qos-wiring-assertion-key-for-tests-1234567890"
	h.EnableNetworkAccess(identity.ForwardedAccess{Secret: assertionSecret})
	goodToken := identity.ForwardedToken(assertionSecret, identity.User{Username: "owner", Role: identity.NetworkAdmin})

	snap, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	expected := snap.Current.ID
	applyInput := func(id, actor string) []byte {
		raw, err := json.Marshal(NetworkApply{
			RequestID: id, Actor: actor, Reason: "no-qos wiring",
			ExpectedRevision: expected,
			ConfirmSeconds:   120, CreatedAt: time.Now().UTC(),
			Candidate: json.RawMessage(`{"version":1,"interfaces":[{"id":"inside","name":"testlan0","kind":"physical","role":"lan","mtu":1500,"dhcpClient":"none","management":true,"addresses":["198.51.100.1/24"]}]}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	post := func(auth string, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", NetworkPrefix+"apply", strings.NewReader(string(body)))
		r.Header.Set("Content-Type", "application/json")
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	if rec := post(goodToken, applyInput("feedfacefeedfacefeedfacefeedface", "owner")); rec.Code != http.StatusAccepted {
		t.Fatalf("authorized network apply without QoS wired must be admitted, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := post(identity.ForwardedToken("a-different-secret", identity.User{Username: "intruder", Role: identity.NetworkAdmin}), applyInput("beadbeadbeadbeadbeadbeadbeadbead", "intruder")); rec.Code != http.StatusForbidden {
		t.Fatalf("a wrong-identity apply must be refused, got %d", rec.Code)
	}
}
