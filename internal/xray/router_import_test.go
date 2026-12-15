// xray/router_import_test.go: share-link to router outbound shaping
// — the vless+tls path binds with a derived id and the credential
// kept out of any persisted structure; everything else refuses with
// the exact reason.
package xray

import (
	"strings"
	"testing"
)

func TestRouterOutboundFromVlessTLSLink(t *testing.T) {
	link := "vless://0f2c1a9e-7b3d-4c8a-9d2e-6f1a0b5c4d3e@203.0.113.9:443?encryption=none&security=tls&sni=upstream.example&type=tcp#Edge-01"
	parsed, err := ParseConnectionURI(link)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	draft, err := RouterOutboundFromParsedConnection(parsed.ParsedConnection)
	if err != nil {
		t.Fatalf("shape: %v", err)
	}
	if err := ValidateRouterOutboundDraft(draft); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if draft.Protocol != "vless" || draft.Address != "203.0.113.9" || draft.Port != 443 {
		t.Fatalf("endpoint shape mismatch: %+v", draft)
	}
	if draft.ServerName != "upstream.example" {
		t.Fatalf("SNI must be carried for TLS verification: %+v", draft)
	}
	if draft.CredentialPlaintext != "0f2c1a9e-7b3d-4c8a-9d2e-6f1a0b5c4d3e" {
		t.Fatalf("credential must be carried for sealing, not persisted: %q", draft.CredentialPlaintext)
	}
	if !strings.HasPrefix(draft.ID, "router-") || len(draft.ID) > 32 {
		t.Fatalf("derived id must be canonical and bounded: %q", draft.ID)
	}
}

func TestRouterOutboundRefusesNonVlessPaths(t *testing.T) {
	cases := []struct {
		name string
		link string
		want string
	}{
		{"trojan", "trojan://hunter2@203.0.113.9:443?security=tls&sni=a.example#t", "trojan links"},
		{"vmess", "vmess://eyJhZGQiOiAiMjAzLjAuMTEzLjkiLCAicG9ydCI6IDQ0MywgImlkIjogIjBmMmMxYTllLTdiM2QtNGM4YS05ZDJlLTZmMWEwYjVjNGQzZSIsICJzY3kiOiAiYXV0byIsICJuZXQiOiAidGNwIiwgInRscyI6ICJ0bHMiLCAic25pIjogInZtLmV4YW1wbGUifQ==", "vless+tls"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := ParseConnectionURI(tc.link)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			draft, err := RouterOutboundFromParsedConnection(parsed.ParsedConnection)
			if err == nil {
				t.Fatal("a non-vless+tls link must be refused")
			}
			if draft.Refused == "" || !strings.Contains(draft.Refused, tc.want) {
				t.Fatalf("refusal must name the exact reason, got %q", draft.Refused)
			}
		})
	}
}

func TestRouterOutboundRefusesSNILessVless(t *testing.T) {
	link := "vless://0f2c1a9e-7b3d-4c8a-9d2e-6f1a0b5c4d3e@203.0.113.9:443?encryption=none&security=tls&type=tcp#NoSNI"
	parsed, err := ParseConnectionURI(link)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, err := RouterOutboundFromParsedConnection(parsed.ParsedConnection); err == nil || !strings.Contains(err.Error(), "SNI") {
		t.Fatalf("an SNI-less vless+tls link must be refused, got %v", err)
	}
}
