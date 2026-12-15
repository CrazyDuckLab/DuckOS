package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// TestReadLinkFactsFromRealKernel reads the actual /sys/class/net on
// the Linux host: the test only pins the shape (no panic, valid
// JSON), whatever bridges/bonds exist.
func TestReadLinkFactsFromRealKernel(t *testing.T) {
	snap := ReadLinkFacts("/sys/class/net")
	if snap.SchemaVersion != 1 {
		t.Fatalf("schema %d", snap.SchemaVersion)
	}
	if snap.Bridges == nil || snap.Bonds == nil {
		t.Fatal("nil slices must render as empty in JSON")
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(raw) {
		t.Fatal("invalid json")
	}
}

// TestReadLinkFactsFixture builds a synthetic /sys/class/net tree and
// pins the parsing contract: bridge members from brif/, vlan_filtering
// and stp_state flags, bond mode/slaves, LACP aggregate honesty.
func TestReadLinkFactsFixture(t *testing.T) {
	root := t.TempDir()
	mk := func(rel string, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Bridge br0 with two members, VLAN filtering on, STP off.
	if err := os.MkdirAll(filepath.Join(root, "br0", "brif"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"eth0", "eth1"} {
		if err := os.Mkdir(filepath.Join(root, "br0", "brif", m), 0700); err != nil {
			t.Fatal(err)
		}
	}
	mk("br0/bridge/vlan_filtering", "1\n")
	mk("br0/bridge/stp_state", "0\n")
	// Bond bond0 in 802.3ad with two slaves.
	if err := os.MkdirAll(filepath.Join(root, "bond0", "bonding"), 0700); err != nil {
		t.Fatal(err)
	}
	mk("bond0/bonding/mode", "802.3ad 4\n")
	mk("bond0/bonding/slaves", "eth2 eth3\n")
	mk("bond0/slave_eth2/ad_actor_oper_port_state", "0x3f\n")
	mk("bond0/slave_eth3/ad_actor_oper_port_state", "0x3f\n")
	// Plain interface: neither bridge nor bond.
	mk("eth0/operstate", "up\n")

	snap := ReadLinkFacts(root)
	if len(snap.Bridges) != 1 || snap.Bridges[0].Name != "br0" {
		t.Fatalf("bridges %+v", snap.Bridges)
	}
	br := snap.Bridges[0]
	if len(br.Members) != 2 || br.Members[0] != "eth0" || br.Members[1] != "eth1" {
		t.Fatalf("members %v", br.Members)
	}
	if !br.VLANFiltering || br.STP {
		t.Fatalf("flags %+v", br)
	}
	if len(snap.Bonds) != 1 || snap.Bonds[0].Name != "bond0" {
		t.Fatalf("bonds %+v", snap.Bonds)
	}
	bond := snap.Bonds[0]
	if bond.Mode != "802.3ad" || len(bond.Members) != 2 {
		t.Fatalf("bond %+v", bond)
	}
	if bond.LACPState != "up" {
		t.Fatalf("lacp state %q", bond.LACPState)
	}

	// Missing slave states are honest.
	if err := os.Remove(filepath.Join(root, "bond0", "slave_eth3", "ad_actor_oper_port_state")); err != nil {
		t.Fatal(err)
	}
	snap2 := ReadLinkFacts(root)
	if snap2.Bonds[0].LACPState != "mixed" {
		t.Fatalf("mixed state = %q", snap2.Bonds[0].LACPState)
	}
}

// TestLinkFactsIPC pins the agent surface: GET serves the snapshot,
// POST and query are refused.
func TestLinkFactsIPC(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc((&Handler{}).ServeLinkFacts))
	defer srv.Close()
	res, err := http.Get(srv.URL + LinkFactsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("status %d", res.StatusCode)
	}
	var snap LinkFactsSnapshot
	if err := json.NewDecoder(res.Body).Decode(&snap); err != nil {
		t.Fatalf("decode: %v", err)
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+LinkFactsPath, nil)
	res2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != 405 {
		t.Fatalf("POST status %d", res2.StatusCode)
	}
}
