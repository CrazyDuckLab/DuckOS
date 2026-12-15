package nftlaunch

import (
	"strings"
	"testing"
)

// Acceptance: every batch shape the three DuckOS renderers emit must
// validate. These are the production code paths (fwrules, UPnP,
// network safeapply block form, JSON recovery).
func TestValidateBatchAcceptsRendererOutput(t *testing.T) {
	cases := map[string]string{
		"fwrules non-empty": `# duckos.duckos_fw atomic table replacement
add table inet duckos_fw
delete table inet duckos_fw
add table inet duckos_fw
add chain inet duckos_fw forward { type filter hook forward priority filter ; policy accept ; }
add rule inet duckos_fw forward ip saddr 10.250.0.0/24 tcp dport 443 accept comment "duckos_fw:allow-web"
`,
		"fwrules empty-state": `add table inet duckos_fw
delete table inet duckos_fw
`,
		"upnp atomic replacement": `# duckos.upnp atomic table replacement
add table inet duckos_upnp
delete table inet duckos_upnp
add table inet duckos_upnp
add chain inet duckos_upnp prerouting { type nat hook prerouting priority -100 ; }
add rule inet duckos_upnp prerouting tcp dport 5000 dnat ip to 192.168.7.10:5000 comment "duckos_upnp:m-1"
`,
		"network block form": `destroy table inet duckos
table inet duckos {
 chain input {
  type filter hook input priority filter; policy drop;
  iifname != { "eth0", "lan0" } accept
  iifname "lo" accept
  ct state invalid drop
  ip protocol icmp accept
 }
 chain forward {
  type filter hook forward priority filter; policy accept;
  oifname "wan0" drop
 }
}
`,
		"forward guard": `add table inet duckos
add chain inet duckos duckos_apply_guard { type filter hook forward priority -10; policy drop; }
`,
		"quoted iface in rule": `add rule inet duckos_fw forward iifname "eth0" accept
`,
	}
	for name, batch := range cases {
		if err := ValidateBatch([]byte(batch)); err != nil {
			t.Errorf("%s: renderer output must validate: %v", name, err)
		}
	}
}

// TestF1AuditBypassClasses: adversarial regression tests for the
// parser-differential class the independent audit exploited. Every
// case must be DENIED, and the denial must hold even though the
// batch visually looks like an authorized DuckOS operation.
func TestF1AuditBypassClasses(t *testing.T) {
	denials := map[string]string{
		// The audit's confirmed bypass family: quotes/comments/braces
		// interpreted differently from nft, smuggling a foreign-table
		// command through an authorized-looking statement.
		"quote hiding table cmd":    `add rule inet duckos_fw forward comment "a" ; add table inet eviltab`,
		"quote eating brace":        `table inet duckos_fw { chain c { comment "}" } } add table inet eviltab`,
		"comment eats newline":      `add rule inet duckos_fw forward accept # trailing` + "\ndelete table inet eviltab\n",
		"unterminated string":       `add rule inet duckos_fw forward comment "open`,
		"unterminated string EOF":   `add rule inet duckos_fw forward comment "open\n`,
		"line continuation":         "add rule inet duckos_fw forward accept \\\n; delete table inet eviltab\n",
		"unsupported escape":        `add rule inet duckos_fw forward comment "a\nb" accept`,
		"brace imbalance":           "table inet duckos_fw { chain c { accept\n",
		"nested blocks":             "table inet duckos_fw { chain c { chain d { } } }",
		"deep nesting":              "table inet duckos_fw { chain c { { } } }",
		"quoted table name":         `add table inet "duckos_fw"`,
		"quoted family":             `add table "inet" duckos_fw`,
		"quoted chain in prefix":    `add rule inet duckos_fw "forward" accept`,
		"foreign table":             "add table inet eviltab\n",
		"foreign family":            "add table ip eviltab\n",
		"rule into foreign table":   "add rule inet eviltab c accept\n",
		"smuggled flush ruleset":    "add rule inet duckos_fw forward accept; flush ruleset\n",
		"flush ruleset":             "flush ruleset\n",
		"destroy ruleset":           "destroy ruleset\n",
		"include":                   "include \"/etc/passwd\"\n",
		"define":                    "define EVIL = 1.2.3.4\n",
		"monitor":                   "monitor rules\n",
		"reset":                     "reset counters table inet duckos\n",
		"element injection":         "add element inet duckos_fw myset { 1.2.3.4 }\n",
		"nested table in block":     "table inet duckos_fw { chain c { table inet eviltab { } } }\n",
		"rule starts add":           "table inet duckos_fw { chain c { add rule inet duckos_fw c accept } }\n",
		"rule starts include":       "table inet duckos_fw { chain c { include \"/x\" } }\n",
		"variable reference":        "table inet duckos_fw { chain c { $x accept } }\n",
		"delete chain foreign":      "delete chain inet eviltab c\n",
		"no family":                 "add table duckos_fw\n",
		"chain def extra words":     "add chain inet duckos_fw c type filter { }\n",
		"chain def foreign keyword": "add chain inet duckos_fw c { include x }\n",
		"chain def string":          `add chain inet duckos_fw c { type "filter" }`,
		"empty block":               "table inet duckos_fw { }",
		"table block with rule":     "table inet duckos_fw { accept }",
		"table block extra head":    "table inet duckos_fw x { }",
		"empty statement semi":      "add table inet duckos_fw ;; delete table inet duckos_fw",
		"leading semi":              "; add table inet duckos_fw",
		"empty":                     "",
		"whitespace only":           "   \n\t  ",
	}
	for name, batch := range denials {
		if err := ValidateBatch([]byte(batch)); err == nil {
			t.Errorf("F1 bypass %q: must be denied, got accepted", name)
		}
	}
}

// TestF1OwnedSyntaxStillAccepted pins the exact syntax DuckOS
// renderers emit so the strict lexer cannot regress into over-denial.
func TestF1OwnedSyntaxStillAccepted(t *testing.T) {
	accepted := []string{
		`add rule inet duckos_fw forward iifname != { "lan0", "wan0" } accept`,
		`add rule inet duckos_fw forward tcp dport { 22, 443 } accept comment "duckos_fw:web"`,
		`add rule inet duckos_upnp prerouting tcp dport 8080 dnat ip to 192.168.7.10:80 comment "duckos_upnp:m-1"`,
		"flush chain inet duckos_fw forward",
		"flush table inet duckos_fw",
		"delete chain inet duckos_fw forward",
	}
	for _, batch := range accepted {
		if err := ValidateBatch([]byte(batch)); err != nil {
			t.Errorf("owned syntax must be accepted: %v: %v", batch, err)
		}
	}
}

// TestF1LexerMatchesNftInertStrings pins the lexical agreement with
// nft: separators and braces inside quoted strings are inert STRING
// CONTENT (nft executes one harmless rule with that comment), so the
// batch is accepted as a single owned rule — while the same content
// outside a string is a hard denial (see TestF1AuditBypassClasses).
func TestF1LexerMatchesNftInertStrings(t *testing.T) {
	accepted := []string{
		`add rule inet duckos_fw forward comment "x; delete table inet eviltab"`,
		`add rule inet duckos_fw forward comment "a#b" accept`,
		`add rule inet duckos_fw forward comment "a\"b; flush ruleset" accept`,
		`add rule inet duckos_fw forward {bad} accept`,
	}
	for _, batch := range accepted {
		if err := ValidateBatch([]byte(batch)); err != nil {
			t.Errorf("inert-string owned rule must be accepted: %v: %v", batch, err)
		}
	}
}

func TestValidateBatchByteAndStatementCaps(t *testing.T) {
	if err := ValidateBatch([]byte(strings.Repeat("add rule inet duckos_fw forward accept\n", 1+MaxBatchBytes/40))); err == nil {
		t.Fatal("byte-oversized batch must be denied")
	}
	if err := ValidateBatch([]byte(strings.Repeat("add rule inet duckos_fw forward accept\n", MaxStatements+1))); err == nil {
		t.Fatal("statement-oversized batch must be denied")
	}
}

func TestValidateReadTarget(t *testing.T) {
	for _, tbl := range []string{"duckos", "duckos_fw", "duckos_upnp"} {
		if err := ValidateReadTarget("inet", tbl); err != nil {
			t.Errorf("owned table %s rejected: %v", tbl, err)
		}
	}
	for _, tc := range [][2]string{{"inet", "filter"}, {"ip", "duckos"}, {"inet", ""}, {"", "duckos"}, {"arp", "duckos"}} {
		if err := ValidateReadTarget(tc[0], tc[1]); err == nil {
			t.Errorf("read target %v must be denied", tc)
		}
	}
}

// TestF2JSONStrictness: the JSON wrapper must never authorize a
// different object than the kernel executes.
func TestF2JSONStrictness(t *testing.T) {
	owned := func() string {
		return `{"nftables":[
			{"destroy":{"table":{"family":"inet","name":"duckos"}}},
			{"add":{"table":{"family":"inet","name":"duckos"}}},
			{"add":{"chain":{"family":"inet","table":"duckos","name":"input","type":"filter","hook":"input","prio":0,"policy":"drop"}}},
			{"add":{"rule":{"family":"inet","table":"duckos","chain":"input","expr":[{"accept":null}]}}}
		]}`
	}
	if err := ValidateJSONBatch([]byte(owned())); err != nil {
		t.Fatalf("trusted recovery JSON must validate: %v", err)
	}

	denials := map[string]string{
		"duplicate key in command": `{"nftables":[{"add":{"table":{"family":"inet","name":"duckos"}},{"delete":{"table":{"family":"inet","name":"filter"}}}]}`,
		"duplicate key in object":  `{"nftables":[{"add":{"table":{"family":"inet","name":"duckos","name":"filter"}}}]}`,
		"duplicate nftables key":   `{"nftables":[],"nftables":[]}`,
		"unknown document key":     `{"nftables":[],"meta":1}`,
		"trailing content":         `{"nftables":[]} {}`,
		"unknown verb":             `{"nftables":[{"rename":{"table":{"family":"inet","name":"duckos"}}}]}`,
		"unknown kind":             `{"nftables":[{"add":{"socket":{"family":"inet","table":"duckos"}}}]}`,
		"unknown field":            `{"nftables":[{"add":{"table":{"family":"inet","name":"duckos","evil":1}}}]}`,
		"handle on add":            `{"nftables":[{"add":{"rule":{"family":"inet","table":"duckos","chain":"c","handle":7,"expr":[]}}}]}`,
		"flush chain json":         `{"nftables":[{"flush":{"chain":{"family":"inet","table":"duckos","name":"c"}}}]}`,
		"flush ruleset json":       `{"nftables":[{"flush":{"ruleset":{"family":"inet","name":"x"}}}]}`,
		"two kinds one command":    `{"nftables":[{"add":{"table":{"family":"inet","name":"duckos"},"chain":{"family":"inet","table":"duckos","name":"c"}}}]}`,
		"foreign family json":      `{"nftables":[{"add":{"table":{"family":"ip","name":"duckos"}}}]}`,
		"foreign table json":       `{"nftables":[{"add":{"table":{"family":"inet","name":"filter"}}}]}`,
		"rule into foreign json":   `{"nftables":[{"add":{"rule":{"family":"inet","table":"filter","chain":"c","expr":[]}}}]}`,
		"missing family":           `{"nftables":[{"add":{"table":{"name":"duckos"}}}]}`,
		"missing table on rule":    `{"nftables":[{"add":{"rule":{"family":"inet","chain":"c","expr":[]}}}]}`,
		"kind not object":          `{"nftables":[{"add":{"table":"duckos"}}]}`,
		"payload not object":       `{"nftables":[{"add":7}]}`,
		"entry not object":         `{"nftables":[7]}`,
		"no nftables":              `{"commands":[]}`,
		"nested dup deep":          `{"nftables":[{"add":{"rule":{"family":"inet","table":"duckos","chain":"c","expr":[{"match":{"op":"==","op":"!="}}]}}}]}`,
		"array entries":            `{"nftables":[["add"]]}`,
	}
	for name, doc := range denials {
		if err := ValidateJSONBatch([]byte(doc)); err == nil {
			t.Errorf("F2 bypass %q: must be denied", name)
		}
	}
}

func TestRedactStyleErrors(t *testing.T) {
	// Error text must never echo a full attacker-controlled payload.
	err := ValidateBatch([]byte(`add rule inet duckos_fw forward comment "super-secret-hostname-12345" 1`))
	if err != nil && strings.Contains(err.Error(), "super-secret-hostname") {
		t.Fatalf("error must not echo the payload: %v", err)
	}
}

func TestPortalSetIsScopedAndConstant(t *testing.T) {
	valid := `table inet duckos_portal {
 set portal_auth {
 type ipv4_addr
 flags interval,timeout
 elements = { 192.0.2.1 timeout 1500ms, 192.0.2.2 timeout 2000ms }
 }
 chain portal_fwd {
 ip saddr @portal_auth accept
 drop
 }
}`
	if err := ValidateTextBatch([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for name, changed := range map[string]string{
		"foreign table":     strings.Replace(valid, "duckos_portal", "host_firewall", 1),
		"other owned table": strings.Replace(valid, "duckos_portal", "duckos", 1),
		"other set":         strings.Replace(valid, "portal_auth", "unowned", 1),
		"quoted set":        strings.Replace(valid, "set portal_auth", `set "portal_auth"`, 1),
		"map":               strings.Replace(valid, "set portal_auth", "map portal_auth", 1),
		"wrong type":        strings.Replace(valid, "ipv4_addr", "inet_service", 1),
		"duplicate type":    strings.Replace(valid, "type ipv4_addr", "type ipv4_addr; type ipv4_addr", 1),
		"typeof":            strings.Replace(valid, "type ipv4_addr", "typeof ip saddr", 1),
		"variable":          strings.Replace(valid, "192.0.2.1 timeout 1500ms", "$external", 1),
		"verdict":           strings.Replace(valid, "192.0.2.1 timeout 1500ms", "192.0.2.1 : jump outside", 1),
		"nested command":    strings.Replace(valid, "192.0.2.1 timeout 1500ms", "192.0.2.1; delete table inet foreign", 1),
		"outside command":   valid + "\ndelete table inet foreign\n",
		"unbounded timeout": strings.Replace(valid, "1500ms", "86400001ms", 1),
		"zero timeout":      strings.Replace(valid, "1500ms", "0ms", 1),
		"other duration":    strings.Replace(valid, "1500ms", "1h", 1),
		"extra attribute":   strings.Replace(valid, "type ipv4_addr", "type ipv4_addr; include /etc/nftables.conf", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := ValidateTextBatch([]byte(changed)); err == nil {
				t.Fatal("unsafe set accepted")
			}
		})
	}
}

func TestTunnelNetsSetIsOwnedAndCanonical(t *testing.T) {
	// The network renderer's declared tunnelled-client set (the live
	// witness: outputs/codex-handoff-da7dbeb-reaccept — the first
	// ordinary apply on the new render was refused by THIS boundary
	// before the set was owned).
	valid := `table inet duckos {
 set tunnel_nets {
 type ipv4_addr
 flags interval
 elements = { 10.77.0.0/24, 10.88.0.0/24 }
 }
 chain forward {
 type filter hook forward priority filter; policy drop;
 ip saddr @tunnel_nets ip daddr @tunnel_nets counter accept comment "tunnel-net"
 }
}`
	if err := ValidateTextBatch([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for name, changed := range map[string]string{
		"foreign table":     strings.Replace(valid, "inet duckos", "inet host_fw", 1),
		"portal table":      strings.Replace(valid, "inet duckos", "inet duckos_portal", 1),
		"other set":         strings.Replace(valid, "tunnel_nets", "unowned", 1),
		"quoted set":        strings.Replace(valid, "set tunnel_nets", `set "tunnel_nets"`, 1),
		"map":               strings.Replace(valid, "set tunnel_nets", "map tunnel_nets", 1),
		"wrong type":        strings.Replace(valid, "ipv4_addr", "inet_service", 1),
		"typeof":            strings.Replace(valid, "type ipv4_addr", "typeof ip saddr", 1),
		"timeout flags":     strings.Replace(valid, "flags interval", "flags interval,timeout", 1),
		"variable":          strings.Replace(valid, "10.77.0.0/24", "$nets", 1),
		"host bits":         strings.Replace(valid, "10.77.0.0/24", "10.77.0.5/24", 1),
		"whole space":       strings.Replace(valid, "10.77.0.0/24", "0.0.0.0/0", 1),
		"ipv6":              strings.Replace(valid, "10.77.0.0/24", "2001:db8::/32", 1),
		"non-prefix":        strings.Replace(valid, "10.77.0.0/24", "10.77.0.1", 1),
		"verdict":           strings.Replace(valid, "10.77.0.0/24", "10.77.0.0/24 : drop", 1),
		"nested command":    strings.Replace(valid, "10.77.0.0/24", "10.77.0.0/24; delete table inet foreign", 1),
		"extra attribute":   strings.Replace(valid, "type ipv4_addr", "type ipv4_addr; include /etc/nftables.conf", 1),
		"missing elements":  strings.Replace(valid, " elements = { 10.77.0.0/24, 10.88.0.0/24 }", "", 1),
		"duplicate type":    strings.Replace(valid, "type ipv4_addr", "type ipv4_addr; type ipv4_addr", 1),
		"duplicate element": strings.Replace(valid, "10.88.0.0/24", "10.77.0.0/24", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := ValidateTextBatch([]byte(changed)); err == nil {
				t.Fatal("unsafe tunnel_nets set accepted")
			}
		})
	}
}

func TestJSONBatchAdmitsOwnedTunnelNetsSet(t *testing.T) {
	add := `{"nftables":[` +
		`{"add":{"table":{"family":"inet","name":"duckos"}}},` +
		`{"add":{"set":{"family":"inet","name":"tunnel_nets","table":"duckos","type":"ipv4_addr","flags":["interval"],"elem":["10.77.0.0/24","10.88.0.0/24"]}}},` +
		`{"add":{"chain":{"family":"inet","table":"duckos","name":"forward","type":"filter","hook":"forward","prio":0,"policy":"drop"}}}]}`
	if err := ValidateJSONBatch([]byte(add)); err != nil {
		t.Fatalf("owned set JSON batch rejected: %v", err)
	}
	// DeleteBatch replays captured objects with the handle stripped
	// (stableObjects), so the targeted delete carries the body only.
	deleteBatch := `{"nftables":[{"delete":{"set":{"family":"inet","name":"tunnel_nets","table":"duckos","type":"ipv4_addr","flags":["interval"],"elem":["10.77.0.0/24"]}}}]}`
	if err := ValidateJSONBatch([]byte(deleteBatch)); err != nil {
		t.Fatalf("owned set delete rejected: %v", err)
	}
	for name, batch := range map[string]string{
		"foreign set name": `{"nftables":[{"add":{"set":{"family":"inet","name":"other","table":"duckos","type":"ipv4_addr","flags":["interval"]}}}]}`,
		"foreign table":    `{"nftables":[{"add":{"set":{"family":"inet","name":"tunnel_nets","table":"duckos_fw","type":"ipv4_addr","flags":["interval"]}}}]}`,
		"flush set":        `{"nftables":[{"flush":{"set":{"family":"inet","name":"tunnel_nets","table":"duckos"}}}]}`,
		"unknown field":    `{"nftables":[{"add":{"set":{"family":"inet","name":"tunnel_nets","table":"duckos","typeof":"ip saddr"}}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := ValidateJSONBatch([]byte(batch)); err == nil {
				t.Fatal("unsafe JSON set command accepted")
			}
		})
	}
}

func TestTunnelNets6SetIsOwnedAndCanonical(t *testing.T) {
	// Family contract (outputs/codex-handoff-bdfbf9a-reaccept
	// independent_tunnel_family_test.go): the IPv6 declaration renders
	// its own set; the ownership boundary must admit exactly that.
	valid := `table inet duckos {
 set tunnel_nets6 {
 type ipv6_addr
 flags interval
 elements = { fd77::/64, fd88::/64 }
 }
 chain forward {
 type filter hook forward priority filter; policy drop;
 ip6 saddr @tunnel_nets6 ip6 daddr @tunnel_nets6 counter accept comment "tunnel-net"
 }
}`
	if err := ValidateTextBatch([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for name, changed := range map[string]string{
		"ipv4 prefix in v6 set": strings.Replace(valid, "fd77::/64", "10.77.0.0/24", 1),
		"whole space":           strings.Replace(valid, "fd77::/64", "::/0", 1),
		"host bits":             strings.Replace(valid, "fd77::/64", "fd77::1/64", 1),
		"wrong type":            strings.Replace(valid, "type ipv6_addr", "type ipv4_addr", 1),
		"foreign set name":      strings.Replace(valid, "tunnel_nets6", "unowned", 1),
		"variable":              strings.Replace(valid, "fd77::/64", "$nets", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := ValidateTextBatch([]byte(changed)); err == nil {
				t.Fatal("unsafe tunnel_nets6 set accepted")
			}
		})
	}
	// An IPv6 prefix inside the IPv4 set stays refused too.
	mixed := strings.Replace(valid, "set tunnel_nets6", "set tunnel_nets", 1)
	mixed = strings.Replace(mixed, "type ipv6_addr", "type ipv4_addr", 1)
	if err := ValidateTextBatch([]byte(mixed)); err == nil {
		t.Fatal("an IPv6 prefix inside the IPv4 set was accepted")
	}
}

func TestJSONBatchAdmitsOwnedTunnelNets6Set(t *testing.T) {
	add := `{"nftables":[{"add":{"set":{"family":"inet","name":"tunnel_nets6","table":"duckos","type":"ipv6_addr","flags":["interval"],"elem":["fd77::/64","fd88::/64"]}}}]}`
	if err := ValidateJSONBatch([]byte(add)); err != nil {
		t.Fatalf("owned IPv6 set JSON batch rejected: %v", err)
	}
	foreign := `{"nftables":[{"add":{"set":{"family":"inet","name":"tunnel_nets9","table":"duckos","type":"ipv6_addr","flags":["interval"]}}}]}`
	if err := ValidateJSONBatch([]byte(foreign)); err == nil {
		t.Fatal("foreign IPv6 set JSON command accepted")
	}
}
