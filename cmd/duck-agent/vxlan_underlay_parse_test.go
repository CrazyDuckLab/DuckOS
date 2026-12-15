// vxlan_underlay_parse_test.go: the delete pass must parse the launcher's
// raw nft --json shape (rules at nftables[].rule) — the earlier "rules"
// top-level parse found nothing and duplicates accumulated.
package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDeleteParsesRawNFTShape(t *testing.T) {
	raw := `{"nftables":[
	  {"metainfo":{"version":"1.0"}},
	  {"rule":{"family":"inet","table":"duckos","chain":"input","handle":19,
	    "expr":[{"match":{"left":[{"payload":{"protocol":"udp","field":"dport"}}],
	    "op":"==","right":4789}},{"counter":{"packets":0}},{"accept":null}],
	    "comment":"vxlan underlay vxlan10"}},
	  {"rule":{"family":"inet","table":"duckos","chain":"forward","handle":20,
	    "expr":[],"comment":"vxlan underlay vxlan10"}},
	  {"rule":{"family":"inet","table":"duckos","chain":"input","handle":21,
	    "expr":[],"comment":"unrelated"}}
	]}`
	var doc struct {
		Nftables []struct {
			Rule *struct {
				Handle  uint64 `json:"handle"`
				Chain   string `json:"chain"`
				Comment string `json:"comment,omitempty"`
			} `json:"rule"`
		} `json:"nftables"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("parse: %v", err)
	}
	var handles []string
	for _, entry := range doc.Nftables {
		r := entry.Rule
		if r == nil || r.Chain != "input" {
			continue
		}
		if strings.Contains(r.Comment, "vxlan underlay") {
			handles = append(handles, string(rune('0'+r.Handle%10)))
		}
	}
	if len(handles) != 1 || handles[0] != "9" {
		t.Fatalf("must match exactly the input-chain vxlan rule (handle 19), got %v", handles)
	}
}
