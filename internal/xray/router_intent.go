package xray

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
)

// RouterIntent is part of the network journal, never a second identity store.
// Remote credentials reference the existing vault. The initial supported data
// plane is TCP plus fixed-target DNS (TCP/UDP); arbitrary UDP is fail-closed.
// IPv6 clients must be selected explicitly: an IPv4 address does not identify
// the same device's IPv6 address. Unmatched IPv6 on these LANs is blocked.
type RouterIntent struct {
	Version   int              `json:"version"`
	IPv6Mode  string           `json:"ipv6Mode"`
	Outbounds []RouterOutbound `json:"outbounds"`
	Clients   []RouterClient   `json:"clients"`
}
type RouterOutbound struct {
	ID         string  `json:"id"`
	Protocol   string  `json:"protocol"`
	Address    string  `json:"address"`
	Port       int     `json:"port"`
	Credential *KeyRef `json:"credential,omitempty"`
	ServerName string  `json:"serverName,omitempty"`
	// CABundle is an optional trusted certificate bundle, never insecureSkipVerify.
	CABundle *KeyRef `json:"caBundle,omitempty"`
}
type RouterClient struct {
	ID              string   `json:"id"`
	InterfaceID     string   `json:"interfaceId"`
	Sources         []string `json:"sources"`
	DefaultOutbound string   `json:"defaultOutbound"`
	DNSResolver     string   `json:"dnsResolver"`
	DNSOutbound     string   `json:"dnsOutbound"`
	OnFailure       string   `json:"onFailure"`
	// UDP selects the general UDP data-plane decision for this
	// client: "" / "off" keeps the historical fail-closed drop,
	// "proxy" routes UDP through the TPROXY transparent path (the
	// kernel marks and local-delivers the flow to the client's UDP
	// dokodemo listener, which needs the privileged runtime). An
	// unsupported combination is refused in validation, never
	// silently downgraded.
	UDP   string                  `json:"udp,omitempty"`
	Rules []RouterDestinationRule `json:"rules,omitempty"`
}
type RouterDestinationRule struct {
	Domains  []string `json:"domains,omitempty"`
	CIDRs    []string `json:"cidrs,omitempty"`
	Outbound string   `json:"outbound"`
}
type RouterBinding struct {
	ClientID, InterfaceID string
	Sources               []string
	TCPPort, DNSPort      int
	// UDPPort is the TPROXY listener of the client; traffic reaches
	// it only when the client's UDP policy is "proxy".
	UDPPort int
	// UDPProxy mirrors the client's UDP decision so the kernel
	// renderer and the runtime renderer agree without re-deriving.
	UDPProxy bool
}

// RouterSecrets is implemented only by the Agent's purpose-bound vault adapter.
// A caller-supplied endpoint can never select arbitrary vault secret purposes.
type RouterSecrets func(context.Context, KeyRef, string) ([]byte, error)

// tproxyMark is the fwmark the kernel TPROXY path stamps on
// general-UDP flows; the scoped route launcher installs the matching
// local-route rule at a fixed priority.
const tproxyMark = 2

var routerID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
var routerDomain = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

func (r *RouterIntent) Validate() error {
	if r == nil {
		return nil
	}
	if r.Version != 1 || r.IPv6Mode != "explicit-only" || len(r.Outbounds) > 16 || len(r.Clients) == 0 || len(r.Clients) > 32 {
		return errors.New("router proxy: unsupported version, IPv6 policy or object limit")
	}
	known := map[string]bool{"direct": true, "block": true}
	for _, o := range r.Outbounds {
		ip, err := netip.ParseAddr(o.Address)
		if !routerID.MatchString(o.ID) || known[o.ID] || err != nil || !ip.IsGlobalUnicast() || ip.IsUnspecified() || o.Port < 1 || o.Port > 65535 {
			return errors.New("router proxy: invalid outbound identity or literal endpoint")
		}
		if o.Protocol == "socks" {
			if !ip.IsPrivate() || o.Credential != nil || o.CABundle != nil || o.ServerName != "" {
				return errors.New("router proxy: SOCKS is restricted to an explicitly trusted private transport")
			}
		} else if o.Protocol == "vless-tls" {
			if !routerDomain.MatchString(o.ServerName) || !validRouterKey(o.Credential) {
				return errors.New("router proxy: VLESS TLS requires a verified server name and vault credential")
			}
			if o.CABundle != nil && !validRouterKey(o.CABundle) {
				return errors.New("router proxy: invalid CA bundle reference")
			}
		} else {
			return errors.New("router proxy: outbound transport is unavailable")
		}
		known[o.ID] = true
	}
	ids := map[string]bool{}
	prefixes := map[string][]netip.Prefix{}
	for _, c := range r.Clients {
		resolver, err := netip.ParseAddr(c.DNSResolver)
		if !routerID.MatchString(c.ID) || ids[c.ID] || !routerID.MatchString(c.InterfaceID) || len(c.Sources) == 0 || len(c.Sources) > 16 || len(c.Rules) > 64 || !known[c.DefaultOutbound] || !known[c.DNSOutbound] || err != nil || !resolver.IsGlobalUnicast() {
			return errors.New("router proxy: invalid client, outbound or literal resolver policy")
		}
		if c.OnFailure != "fail-closed" && c.OnFailure != "fallback-direct" {
			return errors.New("router proxy: failure behavior must be selected explicitly")
		}
		ids[c.ID] = true
		proxy := c.DefaultOutbound != "direct" && c.DefaultOutbound != "block"
		for _, rule := range c.Rules {
			if !known[rule.Outbound] || len(rule.Domains)+len(rule.CIDRs) == 0 || len(rule.Domains) > 32 || len(rule.CIDRs) > 32 || (len(rule.Domains) > 0 && len(rule.CIDRs) > 0) {
				return errors.New("router proxy: invalid destination rule; domains and CIDRs are separate rule types")
			}
			if rule.Outbound != "direct" && rule.Outbound != "block" {
				proxy = true
			}
			for _, d := range rule.Domains {
				d, ok := strings.CutPrefix(d, "domain:")
				if !ok {
					d, ok = strings.CutPrefix(d, "full:")
				}
				if !ok || len(d) > 253 || !routerDomain.MatchString(d) {
					return errors.New("router proxy: domain rules require canonical full: or domain: names")
				}
			}
			for _, p := range rule.CIDRs {
				v, err := netip.ParsePrefix(p)
				if err != nil || v.Masked().String() != p {
					return errors.New("router proxy: invalid destination CIDR")
				}
			}
		}
		switch c.UDP {
		case "", "off", "proxy":
		default:
			return errors.New("router proxy: client UDP policy must be off or proxy")
		}
		if c.DefaultOutbound == "block" && len(c.Rules) == 0 && c.DNSOutbound != "block" {
			return errors.New("router proxy: blocked clients require blocked DNS")
		}
		if proxy && c.DNSOutbound == "direct" {
			return errors.New("router proxy: proxied destinations require DNS over a selected proxy outbound")
		}
		for _, raw := range c.Sources {
			p, err := netip.ParsePrefix(raw)
			if err != nil || p.Bits() == 0 || p.Addr().Is4In6() || !p.Addr().IsGlobalUnicast() || p.Masked().String() != raw {
				return errors.New("router proxy: invalid canonical client CIDR")
			}
			for _, other := range prefixes[c.InterfaceID] {
				if p.Overlaps(other) {
					return errors.New("router proxy: overlapping client selectors")
				}
			}
			prefixes[c.InterfaceID] = append(prefixes[c.InterfaceID], p)
		}
	}
	return nil
}
func validRouterKey(k *KeyRef) bool {
	return k != nil && k.VaultID != "" && k.Revision != "" && k.KeyID != "" && len(k.VaultID) <= 128 && len(k.Revision) <= 128 && len(k.KeyID) <= 128
}

func (r *RouterIntent) Bindings() ([]RouterBinding, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	if r == nil {
		return nil, nil
	}
	clients := append([]RouterClient(nil), r.Clients...)
	sort.Slice(clients, func(i, j int) bool { return clients[i].ID < clients[j].ID })
	out := make([]RouterBinding, 0, len(clients))
	for i, c := range clients {
		out = append(out, RouterBinding{
			ClientID: c.ID, InterfaceID: c.InterfaceID,
			Sources: append([]string(nil), c.Sources...),
			TCPPort: 16000 + 2*i, DNSPort: 16001 + 2*i,
			// The UDP band is disjoint from the TCP/DNS pair band.
			UDPPort:  16200 + i,
			UDPProxy: c.UDP == "proxy",
		})
	}
	return out, nil
}
func routerTag(id string) string {
	if id == "direct" || id == "block" {
		return id
	}
	return "router-out-" + id
}

// RenderRouterInto prepends per-inbound policy before any legacy catch-all.
// transportDown is trusted Agent observation, never a browser apply field.
// Unknown/absent health does NOT authorize a direct fallback.
func RenderRouterInto(ctx context.Context, base Config, intent *RouterIntent, secret RouterSecrets, transportDown map[string]bool) (Config, error) {
	if err := intent.Validate(); err != nil {
		return Config{}, err
	}
	if intent == nil {
		return base, nil
	}
	raw, err := json.Marshal(base)
	if err != nil {
		return Config{}, errors.New("router proxy: invalid base config")
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, err
	}
	ports := map[int]bool{}
	tags := map[string]bool{}
	for _, in := range cfg.Inbounds {
		ports[in.Port] = true
		tags[in.Tag] = true
	}
	for _, o := range cfg.Outbounds {
		tags[o.Tag] = true
	}
	if !tags["direct"] {
		cfg.Outbounds = append(cfg.Outbounds, Outbound{Tag: "direct", Protocol: "freedom"})
		tags["direct"] = true
	}
	if !tags["block"] {
		cfg.Outbounds = append(cfg.Outbounds, Outbound{Tag: "block", Protocol: "blackhole"})
		tags["block"] = true
	}
	for _, o := range intent.Outbounds {
		tag := routerTag(o.ID)
		if tags[tag] {
			return Config{}, errors.New("router proxy: runtime tag collision")
		}
		tags[tag] = true
		var ob Outbound
		ob.Tag = tag
		if o.Protocol == "socks" {
			ob.Protocol = "socks"
			ob.Settings = routerJSON(map[string]any{"servers": []any{map[string]any{"address": o.Address, "port": o.Port}}})
		} else {
			if secret == nil {
				return Config{}, errors.New("router proxy: protected outbound credential unavailable")
			}
			credential, err := secret(ctx, *o.Credential, "xray-credential")
			if err != nil {
				return Config{}, errors.New("router proxy: protected outbound credential unavailable")
			}
			id := string(credential)
			for i := range credential {
				credential[i] = 0
			}
			if !isValidUUID(id) {
				return Config{}, errors.New("router proxy: protected outbound credential is invalid")
			}
			ob.Protocol = "vless"
			ob.Settings = routerJSON(map[string]any{"vnext": []any{map[string]any{"address": o.Address, "port": o.Port, "users": []any{map[string]any{"id": id, "encryption": "none"}}}}})
			tls := map[string]any{"serverName": o.ServerName, "allowInsecure": false}
			if o.CABundle != nil {
				ca, err := secret(ctx, *o.CABundle, "tls-certificate")
				if err != nil || len(ca) > 128<<10 {
					return Config{}, errors.New("router proxy: protected CA bundle unavailable")
				}
				tls["certificates"] = []any{map[string]any{"certificate": strings.Split(strings.TrimSpace(string(ca)), "\n"), "usage": "verify"}}
				for i := range ca {
					ca[i] = 0
				}
			}
			ob.StreamSettings = routerJSON(map[string]any{"network": "tcp", "security": "tls", "tlsSettings": tls})
		}
		cfg.Outbounds = append(cfg.Outbounds, ob)
	}
	rules := []RoutingRule{}
	bindings, _ := intent.Bindings()
	clients := map[string]RouterClient{}
	for _, c := range intent.Clients {
		clients[c.ID] = c
	}
	for _, b := range bindings {
		c := clients[b.ClientID]
		tcpTag, dnsTag := "router-tcp-"+c.ID, "router-dns-"+c.ID
		udpTag := "router-udp-" + c.ID
		if ports[b.TCPPort] || ports[b.DNSPort] || (b.UDPProxy && ports[b.UDPPort]) || tags[tcpTag] || tags[dnsTag] || (b.UDPProxy && tags[udpTag]) {
			return Config{}, errors.New("router proxy: reserved listener collision")
		}
		ports[b.TCPPort] = true
		ports[b.DNSPort] = true
		tags[tcpTag] = true
		tags[dnsTag] = true
		cfg.Inbounds = append(cfg.Inbounds, Inbound{Tag: tcpTag, Listen: "::", Port: b.TCPPort, Protocol: "dokodemo-door", Settings: routerJSON(map[string]any{"network": "tcp", "followRedirect": true}), StreamSettings: routerJSON(map[string]any{"sockopt": map[string]any{"tproxy": "redirect"}}), Sniffing: &Sniffing{Enabled: true, RouteOnly: true, DestOverride: []string{"http", "tls"}}}, Inbound{Tag: dnsTag, Listen: "::", Port: b.DNSPort, Protocol: "dokodemo-door", Settings: routerJSON(map[string]any{"network": "tcp,udp", "address": c.DNSResolver, "port": 53})})
		if b.UDPProxy {
			// Transparent UDP path: the kernel TPROXYs marked flows to
			// this listener; original destinations are recovered via
			// the transparent socket, so every routing rule below also
			// applies to the UDP flow.
			ports[b.UDPPort] = true
			tags[udpTag] = true
			cfg.Inbounds = append(cfg.Inbounds, Inbound{Tag: udpTag, Listen: "::", Port: b.UDPPort, Protocol: "dokodemo-door", Settings: routerJSON(map[string]any{"network": "udp", "followRedirect": true}), StreamSettings: routerJSON(map[string]any{"sockopt": map[string]any{"tproxy": "transparent", "mark": tproxyMark}})})
		}
		selectTag := func(id string) string {
			if transportDown[id] && id != "direct" && id != "block" {
				if c.OnFailure == "fallback-direct" {
					return "direct"
				}
				return "block"
			}
			return routerTag(id)
		}
		rules = append(rules, RoutingRule{Type: "field", InboundTag: []string{dnsTag}, OutboundTag: selectTag(c.DNSOutbound)})
		rules = append(rules, RoutingRule{Type: "field", InboundTag: []string{tcpTag}, Port: "853", OutboundTag: "block"})
		for _, r := range c.Rules {
			inbound := []string{tcpTag}
			if b.UDPProxy {
				inbound = append(inbound, udpTag)
			}
			rules = append(rules, RoutingRule{Type: "field", InboundTag: inbound, OutboundTag: selectTag(r.Outbound), Domains: append([]string(nil), r.Domains...), IPs: append([]string(nil), r.CIDRs...)})
		}
		if b.UDPProxy {
			rules = append(rules, RoutingRule{Type: "field", InboundTag: []string{udpTag}, OutboundTag: selectTag(c.DefaultOutbound)})
		}
		rules = append(rules, RoutingRule{Type: "field", InboundTag: []string{tcpTag}, OutboundTag: selectTag(c.DefaultOutbound)})
	}
	if cfg.Routing == nil {
		cfg.Routing = &Routing{DomainStrategy: "AsIs"}
	}
	cfg.Routing.Rules = append(rules, cfg.Routing.Rules...)
	return cfg, nil
}
func routerJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("router proxy internal JSON type: %T", v))
	}
	return raw
}
