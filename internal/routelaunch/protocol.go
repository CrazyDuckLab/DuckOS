// Package routelaunch is the scoped privileged route launcher: a
// tiny root-side daemon (CAP_NET_ADMIN only) that programs policy
// routing state on behalf of the zero-capability Agent over a
// SO_PEERCRED-gated Unix socket, mirroring the duck-nft-launcher
// architecture.
//
// The operation set is closed and allow-listed: private route tables
// in the DuckOS range (10000-10999, ADR-0012) and policy rules whose
// priority falls in the managed band (20000-21998) pointing at those
// tables. The main table is unreachable by construction, so a
// launcher bug or a compromised Agent can never rewrite default
// routing.
package routelaunch

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"strconv"
)

// DefaultSocket is the production listen path.
const DefaultSocket = "/run/duckos-agent/route-launcher.sock"

// Table bounds: the DuckOS private policy-table range.
const (
	MinTable = 10000
	MaxTable = 10999
)

// Rule priority bounds: the managed policy-rule band.
const (
	MinRulePriority = 20000
	MaxRulePriority = 21998
)

// MaxOutputBytes bounds one command's captured output.
const MaxOutputBytes = 256 << 10

// MaxFrameBytes bounds one framed request or response.
const MaxFrameBytes = 4 << 20

// Ops is the closed operation set.
const (
	OpPing        = "ping"
	OpRouteShow   = "route-show"
	OpRouteRepl   = "route-replace"
	OpRouteDel    = "route-del"
	OpRuleShow    = "rule-show"
	OpRuleAdd     = "rule-add"
	OpRuleDel     = "rule-del"
	OpAddrShow    = "addr-show"
	OpRouteGlobal = "route-global"
	// OpTPRoxyUp / OpTPRoxyDown install and remove the exact fixed
	// fwmark/local-route pair the general-UDP TPROXY path needs:
	//
	//	ip route replace local 0.0.0.0/0 dev lo table 10900
	//	ip rule add fwmark 0x2/0x2 lookup 10900 priority 18000
	//
	// Table 10900 is inside the owned private range; priority 18000
	// is a dedicated launcher-owned slot below the managed selector
	// band. These ops are allowlist entries, not free-form rules.
	OpTPRoxyUp   = "tproxy-up"
	OpTPRoxyDown = "tproxy-down"
)

// TProxyTable, TProxyMark and TProxyPriority are the fixed local-route
// parameters; the nftables renderer's mark must stay in sync.
const (
	TProxyTable    = 10900
	TProxyMark     = "0x2/0x2"
	TProxyPriority = 18000

	// TProxySuppressPriority lets locally generated marked traffic
	// consult the main table first (with any real route winning) so
	// reply traffic leaves for the client instead of looping on lo.
	TProxySuppressPriority = 17998
)

// Request is one launcher operation. Args carries the pre-validated
// route argument tail; every field is re-validated server-side.
type Request struct {
	Op       string   `json:"op"`
	Table    int      `json:"table,omitempty"`
	Args     []string `json:"args,omitempty"`
	Priority int      `json:"priority,omitempty"`
	From     string   `json:"from,omitempty"`
	To       string   `json:"to,omitempty"`
	Fwmark   string   `json:"fwmark,omitempty"`
}

// Response is the bounded command outcome.
type Response struct {
	OK     bool   `json:"ok"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ipArgumentPattern bounds every argv element: printable ASCII, no
// shell metacharacters are possible through exec directly, but the
// bound keeps hostile payloads out of logs and error strings.
var ipArgumentPattern = regexp.MustCompile(`^[\x21-\x7e]{1,64}$`)

var ifacePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,14}$`)

var cidrPattern = regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}/\d{1,2}$`)

// ValidateRequest enforces the operation allowlist server-side. The
// client validates too; the launcher never trusts the wire.
func ValidateRequest(r Request) ([][]string, error) {
	switch r.Op {
	case OpPing:
		return nil, nil
	case OpRouteShow:
		if err := validateTable(r.Table); err != nil {
			return nil, err
		}
		return [][]string{{"route", "show", "table", fmt.Sprint(r.Table)}}, nil
	case OpRouteRepl:
		if err := validateTable(r.Table); err != nil {
			return nil, err
		}
		if len(r.Args) == 0 || len(r.Args) > 16 {
			return nil, errors.New("route-replace needs a bounded argument tail")
		}
		if err := validateRouteTail(r.Args); err != nil {
			return nil, err
		}
		args := []string{"route", "replace", "table", fmt.Sprint(r.Table)}
		for _, a := range r.Args {
			if !ipArgumentPattern.MatchString(a) {
				return nil, fmt.Errorf("route argument %q is not canonical", a)
			}
			args = append(args, a)
		}
		return [][]string{args}, nil
	case OpRouteDel:
		if err := validateTable(r.Table); err != nil {
			return nil, err
		}
		if len(r.Args) > 16 {
			return nil, errors.New("route-del argument tail out of bounds")
		}
		if err := validateRouteTail(r.Args); err != nil {
			return nil, err
		}
		args := []string{"route", "del", "table", fmt.Sprint(r.Table)}
		for _, a := range r.Args {
			if !ipArgumentPattern.MatchString(a) {
				return nil, fmt.Errorf("route argument %q is not canonical", a)
			}
			args = append(args, a)
		}
		return [][]string{args}, nil
	case OpRuleShow:
		return [][]string{{"rule", "show"}}, nil
	case OpRuleAdd, OpRuleDel:
		if r.Priority < MinRulePriority || r.Priority > MaxRulePriority {
			return nil, fmt.Errorf("rule priority outside the managed band %d-%d", MinRulePriority, MaxRulePriority)
		}
		if err := validateTable(r.Table); err != nil {
			return nil, err
		}
		if r.From != "" && !cidrPattern.MatchString(r.From) {
			return nil, errors.New("rule from must be a canonical CIDR")
		}
		if r.To != "" && !cidrPattern.MatchString(r.To) {
			return nil, errors.New("rule to must be a canonical CIDR")
		}
		if r.Fwmark != "" && !ipArgumentPattern.MatchString(r.Fwmark) {
			return nil, errors.New("rule fwmark is not canonical")
		}
		if r.Op == OpRuleAdd && r.From == "" && r.To == "" && r.Fwmark == "" {
			return nil, errors.New("rule-add needs a selector (from, to or fwmark)")
		}
		// rule-del may identify the entry by priority alone: the
		// applier derives priorities deterministically from the
		// owned table id.
		args := []string{"rule"}
		if r.Op == OpRuleAdd {
			args = append(args, "add")
		} else {
			args = append(args, "del")
		}
		if r.From != "" {
			args = append(args, "from", r.From)
		}
		if r.To != "" {
			args = append(args, "to", r.To)
		}
		if r.Fwmark != "" {
			args = append(args, "fwmark", r.Fwmark)
		}
		args = append(args, "lookup", fmt.Sprint(r.Table), "priority", fmt.Sprint(r.Priority))
		return [][]string{args}, nil
	case OpTPRoxyUp:
		// The reply leg of the transparent path carries the mark too
		// (xray stamps the inbound's sockopt mark on its outbound
		// responses). Without the suppress rule those locally
		// generated replies would resolve into the local table and
		// loop on lo instead of leaving for the client. The ip6 pair
		// mirrors the IPv4 one: local ::/0 in the same owned table
		// and the same fwmark rule with -6.
		return [][]string{
			{"route", "replace", "local", "0.0.0.0/0", "dev", "lo", "table", fmt.Sprint(TProxyTable)},
			{"-6", "route", "replace", "local", "::/0", "dev", "lo", "table", fmt.Sprint(TProxyTable)},
			// The suppress rules are per-family: ip rule and ip -6 rule
			// are separate databases, and without the v6 suppress the
			// locally generated replies would loop on lo exactly like
			// the v4 case.
			{"rule", "add", "iif", "lo", "lookup", "main", "suppress_prefixlength", "0", "priority", fmt.Sprint(TProxySuppressPriority)},
			{"-6", "rule", "add", "iif", "lo", "lookup", "main", "suppress_prefixlength", "0", "priority", fmt.Sprint(TProxySuppressPriority)},
			{"rule", "add", "fwmark", TProxyMark, "lookup", fmt.Sprint(TProxyTable), "priority", fmt.Sprint(TProxyPriority)},
			{"-6", "rule", "add", "fwmark", TProxyMark, "lookup", fmt.Sprint(TProxyTable), "priority", fmt.Sprint(TProxyPriority)},
		}, nil
	case OpTPRoxyDown:
		return [][]string{
			{"rule", "del", "iif", "lo", "lookup", "main", "suppress_prefixlength", "0", "priority", fmt.Sprint(TProxySuppressPriority)},
			{"-6", "rule", "del", "iif", "lo", "lookup", "main", "suppress_prefixlength", "0", "priority", fmt.Sprint(TProxySuppressPriority)},
			{"rule", "del", "fwmark", TProxyMark, "lookup", fmt.Sprint(TProxyTable), "priority", fmt.Sprint(TProxyPriority)},
			{"-6", "rule", "del", "fwmark", TProxyMark, "lookup", fmt.Sprint(TProxyTable), "priority", fmt.Sprint(TProxyPriority)},
			{"route", "del", "local", "0.0.0.0/0", "dev", "lo", "table", fmt.Sprint(TProxyTable)},
			{"-6", "route", "del", "local", "::/0", "dev", "lo", "table", fmt.Sprint(TProxyTable)},
		}, nil
	case OpAddrShow:
		if len(r.Args) != 1 || !ifacePattern.MatchString(r.Args[0]) {
			return nil, errors.New("addr-show needs exactly one canonical interface")
		}
		return [][]string{{"addr", "show", "dev", r.Args[0]}}, nil
	case OpRouteGlobal:
		if len(r.Args) == 0 {
			return [][]string{{"route", "show"}}, nil
		}
		if len(r.Args) != 1 || (r.Args[0] != "4" && r.Args[0] != "6") {
			return nil, errors.New("route-global supports only the 4|6 family argument")
		}
		if r.Args[0] == "6" {
			return [][]string{{"-6", "route", "show"}}, nil
		}
		return [][]string{{"-4", "route", "show"}}, nil
	default:
		return nil, fmt.Errorf("unknown operation %q", r.Op)
	}
}

func validateTable(t int) error {
	if t < MinTable || t > MaxTable {
		return fmt.Errorf("table id outside the owned private range %d-%d", MinTable, MaxTable)
	}
	return nil
}

// A printable argv is not a routing boundary. Only the destination and
// the exact next-hop attributes emitted by the multi-WAN adapter are admitted.
// In particular a tail cannot inject another table, vrf, nexthop or verb.
func validateRouteTail(args []string) error {
	if len(args) == 0 || len(args)%2 != 1 {
		return errors.New("route tail is not canonical")
	}
	if args[0] != "default" {
		if _, err := netip.ParsePrefix(args[0]); err != nil {
			return errors.New("route destination is not canonical")
		}
	}
	seen := map[string]bool{}
	for i := 1; i < len(args); i += 2 {
		key, value := args[i], args[i+1]
		if seen[key] {
			return errors.New("duplicate route attribute is not canonical")
		}
		seen[key] = true
		switch key {
		case "dev":
			if !ifacePattern.MatchString(value) {
				return errors.New("route dev is not canonical")
			}
		case "via", "src":
			if _, err := netip.ParseAddr(value); err != nil {
				return errors.New("route address is not canonical")
			}
		case "metric":
			if _, err := strconv.ParseUint(value, 10, 32); err != nil {
				return errors.New("route metric is not canonical")
			}
		case "proto":
			if value != "static" {
				return errors.New("route protocol is not canonical")
			}
		case "scope":
			if value != "link" && value != "global" {
				return errors.New("route scope is not canonical")
			}
		default:
			return errors.New("route attribute is outside the scoped allowlist")
		}
	}
	return nil
}

// EncodeFrame writes one length-prefixed JSON frame.
func EncodeFrame(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(data) > MaxFrameBytes {
		return errors.New("routelaunch: frame exceeds bound")
	}
	var head [4]byte
	binary.BigEndian.PutUint32(head[:], uint32(len(data)))
	if _, err := w.Write(head[:]); err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// DecodeFrame reads one length-prefixed JSON frame.
func DecodeFrame(r io.Reader, v any) error {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n == 0 || n > MaxFrameBytes {
		return errors.New("routelaunch: frame length out of bounds")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}
