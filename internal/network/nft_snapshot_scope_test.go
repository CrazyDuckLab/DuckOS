package network

import (
	"strings"
	"testing"
)

func TestDecodeNFTSnapshotForTableScopesOwnership(t *testing.T) {
	fw := `{"nftables":[{"metainfo":{"version":"1.0.9"}},` +
		`{"table":{"family":"inet","name":"duckos_fw"}},` +
		`{"chain":{"family":"inet","table":"duckos_fw","name":"forward","type":"filter","hook":"forward","prio":0,"policy":"accept"}},` +
		`{"rule":{"family":"inet","table":"duckos_fw","chain":"forward","handle":3,"expr":[{"verdict":{"verdict":"accept"}}]}}]}`
	if _, err := DecodeNFTSnapshotForTable([]byte(fw), "duckos_fw"); err != nil {
		t.Fatalf("owned duckos_fw snapshot rejected: %v", err)
	}
	if _, err := DecodeNFTSnapshotForTable([]byte(fw), "duckos"); err == nil {
		t.Fatal("duckos decoder must reject a duckos_fw snapshot")
	}
	if _, err := DecodeNFTSnapshot([]byte(fw)); err == nil {
		t.Fatal("DecodeNFTSnapshot must stay scoped to the network table")
	}
	net := `{"nftables":[{"table":{"family":"inet","name":"duckos"}}]}`
	if _, err := DecodeNFTSnapshot([]byte(net)); err != nil {
		t.Fatalf("network snapshot rejected: %v", err)
	}
}

func TestDecodeNFTSnapshotAdmitsOwnedTunnelNetsSet(t *testing.T) {
	// Live witness (outputs/codex-handoff-da7dbeb-reaccept): the first
	// ordinary apply on the new render rolled back at the readback —
	// the kernel table carried the declared tunnel_nets set and this
	// contract refused the object as unsupported.
	withSet := `{"nftables":[` +
		`{"table":{"family":"inet","name":"duckos"}},` +
		`{"set":{"family":"inet","name":"tunnel_nets","table":"duckos","type":"ipv4_addr","flags":["interval"],"elem":["10.77.0.0/24","10.88.0.0/24"]}},` +
		`{"chain":{"family":"inet","table":"duckos","name":"forward","type":"filter","hook":"forward","prio":0,"policy":"drop"}}]}`
	snap, err := DecodeNFTSnapshot([]byte(withSet))
	if err != nil {
		t.Fatalf("owned tunnel_nets set rejected: %v", err)
	}
	if _, err := snap.Fingerprint(); err != nil {
		t.Fatalf("fingerprint with the owned set: %v", err)
	}
	batch, err := snap.RestoreBatch()
	if err != nil {
		t.Fatalf("restore batch with the owned set: %v", err)
	}
	if string(batch) == "" || !containsBytes(batch, "tunnel_nets") {
		t.Fatal("restore batch lost the owned set")
	}
	if _, err := DecodeNFTSnapshot([]byte(`{"nftables":[` +
		`{"table":{"family":"inet","name":"duckos"}},` +
		`{"set":{"family":"inet","name":"foreign_set","table":"duckos","type":"ipv4_addr","flags":["interval"]}}]}`)); err == nil {
		t.Fatal("a foreign set inside the managed table must stay refused")
	}
	if _, err := DecodeNFTSnapshotForTable([]byte(withSet), "duckos_fw"); err == nil {
		t.Fatal("the set admission must stay scoped to the owned table")
	}
}

func containsBytes(b []byte, s string) bool {
	return len(string(b)) >= len(s) && (func() bool {
		for i := 0; i+len(s) <= len(string(b)); i++ {
			if string(b[i:i+len(s)]) == s {
				return true
			}
		}
		return false
	})()
}

func TestSnapshotFingerprintIsOrderCanonical(t *testing.T) {
	// The recovery barrier lands between the chains and a declared set
	// in one capture and before the first rule in the guarded
	// expectation (live witness: outputs/codex-handoff-da7dbeb-reaccept
	// — the network recovery latched "managed firewall differs" on the
	// object order alone). The fingerprint must canonicalize the kind
	// groups; only the rules' relative order stays semantic.
	table := `{"table":{"family":"inet","name":"duckos"}}`
	set := `{"set":{"family":"inet","name":"tunnel_nets","table":"duckos","type":"ipv4_addr","flags":["interval"],"elem":["10.77.0.0/24"]}}`
	chainFw := `{"chain":{"family":"inet","table":"duckos","name":"forward","type":"filter","hook":"forward","prio":0,"policy":"drop"}}`
	guard := `{"chain":{"family":"inet","table":"duckos","name":"duckos_apply_guard","type":"filter","hook":"forward","prio":-10,"policy":"drop"}}`
	rule := `{"rule":{"family":"inet","table":"duckos","chain":"forward","expr":[{"verdict":{"verdict":"accept"}}]}}`
	// Each object is its own nftables element (the nft -j envelope).
	// a and b carry the SAME objects; only the enumeration interleaving
	// differs (the barrier sits after the set in one capture, before it
	// in the other).
	a := `{"nftables":[` + table + `,` + set + `,` + chainFw + `,` + guard + `,` + rule + `]}`
	b := `{"nftables":[` + table + `,` + chainFw + `,` + guard + `,` + set + `,` + rule + `]}`
	sa, err := DecodeNFTSnapshot([]byte(a))
	if err != nil {
		t.Fatal(err)
	}
	sb, err := DecodeNFTSnapshot([]byte(b))
	if err != nil {
		t.Fatal(err)
	}
	fa, err := sa.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	fb, err := sb.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if fa != fb {
		t.Fatalf("object-order-only captures must fingerprint identically:\n%s\n%s", fa, fb)
	}
	// The rules' relative order stays semantic.
	swapped := `{"nftables":[` + table + `,` + set + `,` + chainFw + `,` + rule + `,` + rule + `]}`
	sc, err := DecodeNFTSnapshot([]byte(swapped))
	if err != nil {
		t.Fatal(err)
	}
	fc, err := sc.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if fc == fa {
		t.Fatal("a different rule multiset must fingerprint differently")
	}
}

func TestDecodeNFTSnapshotAdmitsOwnedTunnelNets6Set(t *testing.T) {
	withV6 := `{"nftables":[` +
		`{"table":{"family":"inet","name":"duckos"}},` +
		`{"set":{"family":"inet","name":"tunnel_nets6","table":"duckos","type":"ipv6_addr","flags":["interval"],"elem":[{"elem":{"val":"fd77::/64"}}]}}]}`
	snap, err := DecodeNFTSnapshot([]byte(withV6))
	if err != nil {
		t.Fatalf("owned tunnel_nets6 set rejected: %v", err)
	}
	if _, err := snap.Fingerprint(); err != nil {
		t.Fatalf("fingerprint with the owned IPv6 set: %v", err)
	}
	foreign := strings.Replace(withV6, "tunnel_nets6", "foreign6", 1)
	if _, err := DecodeNFTSnapshot([]byte(foreign)); err == nil {
		t.Fatal("a foreign IPv6 set must stay refused")
	}
}
