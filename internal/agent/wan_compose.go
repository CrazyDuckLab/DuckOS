// agent/wan_compose.go: portable (non-linux) WAN composition logic.
// Kept free of build tags so the composition contract is unit-testable
// on every development host; the IPC surface around it (wan_host.go)
// stays linux-only.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/vault"
	"github.com/CrazyDuckLab/DuckOS/internal/wan"
)

// composeWANCandidate merges one provider into the current
// journaled network configuration. Returns the candidate JSON ready
// for SubmitCandidate.
//
// DHCP/static compose addressing onto the link itself. PPPoE and
// plain L2TP compose a dialer instead: the physical link stays
// unaddressed and Interface.PPP carries the tunnel intent; the ppp
// device, its address and the default route belong to pppd (PPPoE)
// or xl2tpd+pppd (L2TP). The network renderer turns PPP intent into
// artifacts inside the same Safe Apply transaction as everything
// else; credentials ride vault references and never enter the
// journaled candidate in plaintext.
func composeWANCandidate(current json.RawMessage, p wan.Provider) (json.RawMessage, error) {
	if len(current) == 0 {
		return nil, errors.New("wan: no enrolled network configuration to compose onto")
	}
	var cfg network.Config
	dec := json.NewDecoder(strings.NewReader(string(current)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("wan: current configuration undecodable: %w", err)
	}
	ifaceID := "wan-" + p.ID
	// Remove any previous composition of this provider, then
	// add the new interface and route entries.
	ifaces := cfg.Interfaces[:0]
	for _, i := range cfg.Interfaces {
		if i.ID != ifaceID {
			ifaces = append(ifaces, i)
		}
	}
	cfg.Interfaces = ifaces
	routes := cfg.Routes[:0]
	for _, r := range cfg.Routes {
		if r.Interface != ifaceID {
			routes = append(routes, r)
		}
	}
	cfg.Routes = routes
	mtu := p.MTU.MTU
	if mtu == 0 {
		mtu = 1500
	}
	entry := network.Interface{
		ID:         ifaceID,
		Name:       p.Link,
		Role:       "wan",
		Kind:       "physical",
		MTU:        mtu,
		DHCPClient: "none",
	}
	switch p.Mode {
	case wan.ModeDHCP:
		entry.DHCPClient = "ipv4"
		entry.AcceptRA = true
	case wan.ModeStatic:
		if p.Static == nil {
			return nil, errors.New("wan: static mode requires a static config")
		}
		entry.Addresses = append(entry.Addresses, p.Static.Address)
	case wan.ModePPPoE:
		if p.PPPoE == nil {
			return nil, errors.New("wan: pppoe mode requires a PPPoE config")
		}
		entry.PPP = &network.PPPSettings{
			Protocol:     "pppoe",
			Username:     p.PPPoE.Username,
			PasswordRef:  p.PPPoE.PasswordRef,
			ServiceName:  p.PPPoE.ServiceName,
			ACName:       p.PPPoE.ACName,
			MRU:          p.MTU.MRU,
			Keepalive:    p.PPPoE.Keepalive,
			MSSClamp:     p.MTU.MSSClamp,
			MSSClampPMTU: p.MTU.MSSClampPMTU,
		}
	case wan.ModeL2TP:
		if p.L2TP == nil {
			return nil, errors.New("wan: l2tp mode requires an L2TP config")
		}
		// Defence in depth: ValidProviderComplete already refuses
		// L2TP/IPsec; composition refuses it a second time so a
		// stale store can never dial an unsupported variant.
		if p.L2TP.PSKRef != "" {
			return nil, errors.New("wan: L2TP/IPsec is not supported")
		}
		entry.PPP = &network.PPPSettings{
			Protocol:     "l2tp",
			Username:     p.L2TP.Username,
			PasswordRef:  p.L2TP.PasswordRef,
			Server:       p.L2TP.Server,
			MRU:          p.MTU.MRU,
			Keepalive:    p.L2TP.Keepalive,
			MSSClamp:     p.MTU.MSSClamp,
			MSSClampPMTU: p.MTU.MSSClampPMTU,
		}
	case wan.ModeCellular:
		// The bearer is ModemManager-owned: the composed interface
		// declares the wwan link (DHCP off, no addresses) so firewall,
		// DNS and Multi-WAN surfaces can reference it, but networkd
		// never fights the modem for addressing. Routes come from the
		// bearer, not from this configuration.
		if p.Link == "" {
			return nil, errors.New("wan: cellular mode requires the wwan link reported by the modem")
		}
		if mtu > 1500 {
			mtu = 1500
		}
	default:
		return nil, fmt.Errorf("wan: mode %s cannot be applied yet", p.Mode)
	}
	cfg.Interfaces = append(cfg.Interfaces, entry)
	// Only a statically addressed WAN owns a rendered default route.
	// PPP uplinks get theirs from the dialer (pppd defaultroute);
	// DHCP learns it from the upstream.
	if p.Mode == wan.ModeStatic && p.Static.Gateway != "" {
		cfg.Routes = append(cfg.Routes, network.Route{
			ID:          ifaceID + "-default",
			Interface:   ifaceID,
			Destination: "0.0.0.0/0",
			Gateway:     p.Static.Gateway,
			Metric:      100,
			Table:       254,
		})
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("wan: composed candidate invalid: %w", err)
	}
	out, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// VaultSecretStore is the slice of the vault lifecycle the WAN host
// needs: store a credential and resolve it back by reference.
type VaultSecretStore interface {
	Put(id, purpose string, plaintext []byte) (vault.Reference, error)
	Resolver() *VaultResolver
}

// PPPSecretsPublisher implements network.PPPSecretsWriter on top of
// the agent vault. PasswordRef values are canonical JSON encodings of
// vault.Reference; the publisher resolves every request at reconcile
// time and hands plaintext only to the secret-file writer, never back
// to the renderer or the journal.
type PPPSecretsPublisher struct {
	Store VaultSecretStore
}

// WriteSecrets resolves every request through the vault. The agent
// binds the concrete pppd secret-file sink (managed section of
// /etc/ppp/chap-secrets and pap-secrets, mode 0600) at wiring time
// via the resolver-backed writer in wan_host.go.
func (p *PPPSecretsPublisher) ResolveAll(ctx context.Context, requests []network.PPPSecretRequest) (map[string][]byte, error) {
	out := make(map[string][]byte, len(requests))
	for _, req := range requests {
		var ref vault.Reference
		if err := json.Unmarshal([]byte(req.PasswordRef), &ref); err != nil {
			return nil, fmt.Errorf("wan: password reference %q is not a vault reference", req.ID)
		}
		secret, err := p.Store.Resolver().Resolve(ctx, ref)
		if err != nil {
			return nil, fmt.Errorf("wan: resolve password for %s: %w", req.ID, err)
		}
		out[req.Username] = secret
	}
	return out, nil
}

// MarshalPasswordRef encodes a vault reference into the canonical
// string form stored in provider configurations.
func MarshalPasswordRef(ref vault.Reference) (string, error) {
	raw, err := json.Marshal(ref)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
