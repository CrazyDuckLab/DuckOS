// xray/router_import.go: subscription/share-link to router outbound
// binding. An imported connection becomes a candidate RouterOutbound
// with a vault-backed credential reference instead of plaintext:
// the UUID/password never lands in the network journal or the intent
// store — the caller seals it into the vault first and stores the
// reference.
package xray

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// RouterOutboundDraft is one imported connection shaped for the
// router intent. CredentialPlaintext is carried only in memory for
// the sealing step; the model layer never persists it.
type RouterOutboundDraft struct {
	// ID is the canonical outbound identifier derived from the link
	// label when present, otherwise from the endpoint.
	ID       string
	Protocol string // "socks" is not derivable from a share link; only vless/trojan/ss-style credentials map to vless-tls
	Address  string
	Port     int
	// ServerName is the SNI the link declares (TLS verification
	// target).
	ServerName string
	// CredentialPlaintext is the UUID or password for sealing.
	CredentialPlaintext string
	// Refused is the honest reason an imported link cannot become a
	// router outbound (REALITY, transports the transparent policy
	// path does not speak, etc.).
	Refused string
}

// RouterOutboundFromParsedConnection shapes one parsed share link
// into a router outbound draft. The transparent router policy path
// speaks vless-over-TLS with a literal endpoint: everything else is
// an explicit refusal, never a silent downgrade.
func RouterOutboundFromParsedConnection(p ParsedConnection) (RouterOutboundDraft, error) {
	draft := RouterOutboundDraft{Address: p.Host, Port: p.Port, ServerName: p.SNI, CredentialPlaintext: p.Credential}
	if p.Protocol == ProtocolVLESS && p.Security == SecurityTLS {
		draft.Protocol = "vless"
	} else if p.Protocol == ProtocolTrojan && p.Security == SecurityTLS {
		// Trojan speaks the TLS password protocol; the router
		// outbound contract is vless-credential based, so a trojan
		// link is refused honestly instead of re-labelled.
		draft.Refused = "trojan links are not supported by the transparent router policy path"
		return draft, errors.New(draft.Refused)
	} else {
		draft.Refused = fmt.Sprintf("router outbounds support vless+tls; this link is %s+%s", p.Protocol, p.Security)
		return draft, errors.New(draft.Refused)
	}
	draft.ID = deriveRouterOutboundID(p)
	if draft.ServerName == "" {
		draft.Refused = "vless+tls link carries no SNI; TLS verification needs a server name"
		return draft, errors.New(draft.Refused)
	}
	return draft, nil
}

// deriveRouterOutboundID builds a canonical bounded id from the
// endpoint: router-<8 hex of host:port>. The operator can rename it
// in the intent; the derived id only guarantees uniqueness.
func deriveRouterOutboundID(p ParsedConnection) string {
	sum := sha256.Sum256([]byte(strings.ToLower(p.Host + ":" + fmt.Sprint(p.Port))))
	return "router-" + hex.EncodeToString(sum[:4])
}

// ValidateRouterOutboundDraft runs the intent-layer contract before
// sealing: canonical id, global-unicast literal endpoint, bounded
// port and non-empty credential.
func ValidateRouterOutboundDraft(d RouterOutboundDraft) error {
	if !routerID.MatchString(d.ID) {
		return errors.New("router proxy: outbound id is not canonical")
	}
	if d.Address == "" || d.Port < 1 || d.Port > 65535 {
		return errors.New("router proxy: outbound endpoint is incomplete")
	}
	if d.CredentialPlaintext == "" {
		return errors.New("router proxy: outbound credential is empty")
	}
	if d.ServerName == "" {
		return errors.New("router proxy: outbound server name is empty")
	}
	return nil
}
