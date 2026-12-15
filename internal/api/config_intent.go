// api/config_intent.go: the desired-objects → candidate translation.
//
// The web editors express changes as ConfigIntent.objects[] — typed
// create/update/delete records (dhcp.subnet, dns.zone). The Engine's
// diff/apply take a full network.Config candidate, so the API layer
// composes the candidate: it loads the current configuration and
// applies every desired object on top. A `desired: null` deletes the
// object. The translation is pure and unit-tested; nothing here
// touches runtime state.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/CrazyDuckLab/DuckOS/internal/engine"
	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

func context0() context.Context { return context.Background() }

func bytesReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }

// desiredIntent is the wire shape of the web editors' body:
// {"desired": {"objects": [...]}}.
type desiredIntent struct {
	Objects []desiredObject `json:"objects"`
}

type desiredObject struct {
	Kind    string          `json:"kind"`
	ID      string          `json:"id,omitempty"`
	Desired json.RawMessage `json:"desired"`
	// Revision is the optimistic-concurrency handle the editors attach
	// to update/delete intents. The strict decoder must ACCEPT it (the
	// old decoder rejected the field before reading the config — live
	// witness: the audit's EditRevisionWire contract). It mirrors the
	// object's revision; the candidate itself carries no revision.
	Revision string `json:"revision,omitempty"`
}

// desiredObjectApply is one apply-time record: kind, identity and
// the decoded desired state (nil = delete).
type desiredObjectApply struct {
	kind      string
	id        string
	subnet    string // dhcp.subnet selector
	ifaceID   string // network.interface delete selector
	ifaceVLAN *struct {
		VLANID     int    `json:"vlanId"`
		Name       string `json:"name"`
		Parent     string `json:"parent"`
		IPv4       string `json:"ipv4"`
		IPv4Prefix int    `json:"ipv4Prefix"`
	}
	desired   *network.DHCPServer
	record    *network.Record // dns.zone desired
	upstreams []string        // dns.upstreams desired (full replacement)
	policy    *network.LeakProtection
}

// bodyCarriesDesired reports whether the body names desired objects
// (the web editors' shape). Bodies with an explicit candidate or
// neither key pass through to the Engine unchanged, preserving its
// own typed refusal behaviour.
func bodyCarriesDesired(body []byte) bool {
	var probe struct {
		Desired json.RawMessage `json:"desired"`
	}
	return json.Unmarshal(body, &probe) == nil && len(probe.Desired) > 0
}

// patchCandidate rewrites the body with the composed candidate so the
// Engine decode sees its native shape.
func patchCandidate(body []byte, candidate json.RawMessage) []byte {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return body
	}
	m["candidate"] = candidate
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

// resolveCandidate turns a diff/apply body into the Engine
// candidate. Bodies that already carry `candidate` pass through
// untouched; bodies carrying `desired` are composed against the
// current configuration.
func resolveCandidate(cfg *engine.Config, body []byte) (json.RawMessage, error) {
	var probe struct {
		Candidate json.RawMessage `json:"candidate"`
		Desired   json.RawMessage `json:"desired"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return nil, err
	}
	if len(probe.Candidate) > 0 {
		return probe.Candidate, nil
	}
	if len(probe.Desired) == 0 {
		return nil, errors.New("config body carries neither candidate nor desired objects")
	}
	var intent desiredIntent
	dec := json.NewDecoder(bytesReader(probe.Desired))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&intent); err != nil {
		return nil, fmt.Errorf("desired intent is not canonical: %w", err)
	}
	if len(intent.Objects) == 0 {
		return nil, errors.New("desired intent has no objects")
	}
	currentDoc, err := cfg.CurrentNetwork(context0())
	if err != nil {
		return nil, fmt.Errorf("current configuration unavailable: %w", err)
	}
	current := currentDoc.Configuration
	for _, obj := range intent.Objects {
		applied, err := decodeDesiredObject(obj)
		if err != nil {
			return nil, err
		}
		if err := applyDesiredObject(&current, applied); err != nil {
			return nil, err
		}
	}
	out, err := json.Marshal(current)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// decodeDesiredObject decodes one object by kind. Unknown kinds are
// refused: the API never forwards an object the Engine cannot model.
func decodeDesiredObject(obj desiredObject) (desiredObjectApply, error) {
	out := desiredObjectApply{kind: obj.Kind, id: obj.ID}
	switch obj.Kind {
	case "dhcp.subnet":
		if len(obj.Desired) == 0 || string(obj.Desired) == "null" {
			if obj.ID == "" {
				return out, errors.New("dhcp.subnet delete needs the object id")
			}
			out.subnet = obj.ID
			return out, nil
		}
		var form struct {
			Subnet       string `json:"subnet"`
			RangeStart   string `json:"rangeStart"`
			RangeEnd     string `json:"rangeEnd"`
			Gateway      string `json:"gateway"`
			LeaseSeconds int    `json:"leaseSeconds"`
		}
		if err := json.Unmarshal(obj.Desired, &form); err != nil {
			return out, fmt.Errorf("dhcp.subnet desired is not canonical: %w", err)
		}
		if form.Subnet == "" || form.RangeStart == "" || form.RangeEnd == "" {
			return out, errors.New("dhcp.subnet needs subnet, rangeStart and rangeEnd")
		}
		prefix, err := netip.ParsePrefix(form.Subnet)
		if err != nil {
			return out, fmt.Errorf("dhcp.subnet prefix is invalid: %w", err)
		}
		start, err := netip.ParseAddr(form.RangeStart)
		if err != nil || !prefix.Contains(start) {
			return out, errors.New("dhcp.subnet rangeStart is not inside the subnet")
		}
		end, err := netip.ParseAddr(form.RangeEnd)
		if err != nil || !prefix.Contains(end) {
			return out, errors.New("dhcp.subnet rangeEnd is not inside the subnet")
		}
		out.subnet = form.Subnet
		out.desired = &network.DHCPServer{
			Start:        form.RangeStart,
			End:          form.RangeEnd,
			LeaseSeconds: form.LeaseSeconds,
			Gateway:      form.Gateway,
		}
		return out, nil
	case "dns.zone":
		if len(obj.Desired) == 0 || string(obj.Desired) == "null" {
			if obj.ID == "" {
				return out, errors.New("dns.zone delete needs the object id")
			}
			out.id = obj.ID
			return out, nil
		}
		var rec network.Record
		if err := json.Unmarshal(obj.Desired, &rec); err != nil {
			return out, fmt.Errorf("dns.zone desired is not canonical: %w", err)
		}
		if rec.Name == "" || rec.Address == "" {
			return out, errors.New("dns.zone record needs name and address")
		}
		out.record = &rec
		return out, nil
	case "dns.upstreams":
		// Full replacement of the upstream list: a partial patch would
		// make the resulting resolver policy ambiguous. An empty list
		// is a valid desired (dnsmasq falls back to its compiled
		// defaults) but only through an explicit array.
		var form struct {
			Upstreams []string `json:"upstreams"`
		}
		if len(obj.Desired) == 0 || string(obj.Desired) == "null" {
			return out, errors.New("dns.upstreams needs an explicit upstreams array; use the network delete path to clear DNS")
		}
		dec := json.NewDecoder(bytes.NewReader(obj.Desired))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&form); err != nil {
			return out, fmt.Errorf("dns.upstreams desired is not canonical: %w", err)
		}
		if len(form.Upstreams) > 16 {
			return out, errors.New("dns.upstreams exceeds the 16-entry bound")
		}
		for _, u := range form.Upstreams {
			addr, err := netip.ParseAddr(strings.TrimSpace(u))
			if err != nil || !addr.IsValid() || addr.IsMulticast() || addr.IsUnspecified() {
				return out, fmt.Errorf("dns.upstreams entry %q is not a usable resolver address", u)
			}
			out.upstreams = append(out.upstreams, addr.String())
		}
		return out, nil
	case "dns.policy":
		var form struct {
			Mode string `json:"mode"`
		}
		if len(obj.Desired) == 0 || string(obj.Desired) == "null" {
			return out, errors.New("dns.policy needs an explicit mode object")
		}
		dec := json.NewDecoder(bytes.NewReader(obj.Desired))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&form); err != nil {
			return out, fmt.Errorf("dns.policy desired is not canonical: %w", err)
		}
		lp := &network.LeakProtection{Mode: form.Mode}
		if err := lp.Validate(); err != nil {
			return out, err
		}
		out.policy = lp
		return out, nil
	case "network.interface":
		// The VLAN editor's intent (VLAN_BINDING composes the same
		// shape). The id selector is the interface id; a create carries
		// no id.
		if len(obj.Desired) == 0 || string(obj.Desired) == "null" {
			if obj.ID == "" {
				return out, errors.New("network.interface delete needs the object id")
			}
			out.ifaceID = obj.ID
			return out, nil
		}
		var form struct {
			VLANID     int    `json:"vlanId"`
			Name       string `json:"name"`
			Parent     string `json:"parent"`
			IPv4       string `json:"ipv4"`
			IPv4Prefix int    `json:"ipv4Prefix"`
		}
		if err := json.Unmarshal(obj.Desired, &form); err != nil {
			return out, fmt.Errorf("network.interface desired is not canonical: %w", err)
		}
		if form.VLANID < 1 || form.VLANID > 4094 || form.Name == "" || form.Parent == "" {
			return out, errors.New("network.interface needs a canonical VLAN id, name and parent")
		}
		out.ifaceVLAN = &form
		return out, nil
	default:
		return out, fmt.Errorf("unsupported desired object kind %q", obj.Kind)
	}
}

// applyDesiredObject mutates the candidate. dhcp.subnet attaches a
// DHCPServer onto the LAN interface whose address prefix contains the
// declared subnet — the interface is derived, never hand-typed, so a
// scope cannot land on the wrong LAN. dns.zone replaces by name.
func applyDesiredObject(cfg *network.Config, obj desiredObjectApply) error {
	switch obj.kind {
	case "network.interface":
		// The VLAN editor's intent: create/update composes the VLAN form
		// onto a new sub-interface; delete removes it by id. The parent
		// must exist; the sub-interface inherits the parent's role and
		// management flag (the networkd render and the adapters derive
		// everything else).
		if obj.ifaceVLAN == nil {
			kept := cfg.Interfaces[:0]
			found := false
			for _, i := range cfg.Interfaces {
				if i.ID == obj.ifaceID {
					found = true
					continue
				}
				kept = append(kept, i)
			}
			if !found {
				return fmt.Errorf("network.interface %s does not exist", obj.ifaceID)
			}
			cfg.Interfaces = kept
			return nil
		}
		f := obj.ifaceVLAN
		parent := -1
		for idx := range cfg.Interfaces {
			if cfg.Interfaces[idx].Name == f.Parent {
				parent = idx
				break
			}
		}
		if parent < 0 {
			return fmt.Errorf("network.interface parent %s is not configured", f.Parent)
		}
		iface := network.Interface{
			Name:       f.Name,
			Role:       cfg.Interfaces[parent].Role,
			Kind:       "vlan",
			Parent:     f.Parent,
			VLAN:       f.VLANID,
			MTU:        cfg.Interfaces[parent].MTU,
			DHCPClient: "none",
		}
		if f.IPv4 != "" {
			iface.Addresses = append(iface.Addresses, fmt.Sprintf("%s/%d", f.IPv4, f.IPv4Prefix))
		}
		if obj.id != "" {
			// Update in place: keep the id, replace the form fields.
			replaced := false
			for idx := range cfg.Interfaces {
				if cfg.Interfaces[idx].ID == obj.id {
					iface.ID = obj.id
					iface.Management = cfg.Interfaces[idx].Management
					iface.DHCPServer = cfg.Interfaces[idx].DHCPServer
					cfg.Interfaces[idx] = iface
					replaced = true
					break
				}
			}
			if !replaced {
				return fmt.Errorf("network.interface %s does not exist", obj.id)
			}
			return nil
		}
		// Create: derive a stable id from the VLAN id + parent.
		iface.ID = fmt.Sprintf("vlan%d%s", f.VLANID, cfg.Interfaces[parent].ID)
		for _, i := range cfg.Interfaces {
			if i.ID == iface.ID {
				return fmt.Errorf("network.interface %s already exists", iface.ID)
			}
		}
		cfg.Interfaces = append(cfg.Interfaces, iface)
		return nil
	case "dhcp.subnet":
		prefix, err := netip.ParsePrefix(obj.subnet)
		if err != nil {
			return fmt.Errorf("dhcp.subnet selector is invalid: %w", err)
		}
		target := -1
		for i := range cfg.Interfaces {
			iface := cfg.Interfaces[i]
			if iface.Role != "lan" {
				continue
			}
			for _, raw := range iface.Addresses {
				lan, err := netip.ParsePrefix(raw)
				if err == nil && lan.Bits() <= prefix.Bits() && lan.Contains(prefix.Addr()) {
					// Restored from the rc9 witness (protective review;
					// cf. 94ebc9b): an ambiguous selector and the
					// management LAN are refused BEFORE any effect.
					if target >= 0 && target != i {
						return errors.New("dhcp.subnet selector matches multiple LANs")
					}
					target = i
					break
				}
			}
			if target == i && iface.Management {
				return errors.New("dhcp.subnet cannot change the management LAN through the object editor")
			}
		}
		if target < 0 {
			return fmt.Errorf("dhcp.subnet %s does not match any configured LAN", obj.subnet)
		}
		if obj.desired == nil {
			cfg.Interfaces[target].DHCPServer = nil
			return nil
		}
		desired := *obj.desired
		// Preserve existing reservations on update; the scope form
		// manages the pool, the reservations editor owns the static
		// entries.
		if old := cfg.Interfaces[target].DHCPServer; old != nil {
			desired.Reservations = old.Reservations
		}
		cfg.Interfaces[target].DHCPServer = &desired
		return nil
	case "dns.zone":
		if obj.record == nil {
			kept := cfg.DNS.Records[:0]
			for _, r := range cfg.DNS.Records {
				if r.Name != obj.id {
					kept = append(kept, r)
				}
			}
			cfg.DNS.Records = kept
			return nil
		}
		// The record's IDENTITY is its id selector (the editor's update
		// intent carries the ORIGINAL name as the id and the NEW name in
		// the desired). Matching by desired-name only left both the old
		// and the new record in place after a rename (live witness: the
		// audit's rename contract — old.lan edit produced
		// [{old.lan}, {new.lan}]). Replace by id; a name collision with
		// a DIFFERENT id is the documented conflict.
		for i := range cfg.DNS.Records {
			if cfg.DNS.Records[i].Name == obj.id {
				cfg.DNS.Records[i] = *obj.record
				return nil
			}
		}
		for i := range cfg.DNS.Records {
			if cfg.DNS.Records[i].Name == obj.record.Name {
				cfg.DNS.Records[i] = *obj.record
				return nil
			}
		}
		cfg.DNS.Records = append(cfg.DNS.Records, *obj.record)
		return nil
	case "dns.upstreams":
		if cfg.DNS.Upstreams == nil {
			cfg.DNS.Upstreams = []string{}
		}
		cfg.DNS.Upstreams = obj.upstreams
		return nil
	case "dns.policy":
		cfg.DNS.LeakProtection = obj.policy
		return nil
	default:
		return fmt.Errorf("unsupported desired object kind %q", obj.kind)
	}
}
