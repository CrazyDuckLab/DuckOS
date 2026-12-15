// Package brportlaunch is the scoped privileged bridge-port
// launcher: a tiny root-side daemon (CAP_NET_ADMIN only) that
// applies port-security state (locked / mab / learning / flood /
// isolated / guard flags and static FDB allow-entries) on behalf of
// the zero-capability Agent over a SO_PEERCRED-gated Unix socket,
// mirroring the duck-route-launcher architecture.
//
// The operation set is closed: reads (bridge -j -d link, bridge -j
// fdb show) and writes only on interfaces that are currently bridge
// members (verified server-side through /sys/class/net/<port>/brport
// before any mutation). Non-bridge interfaces are unreachable by
// construction, so a compromised Agent can never toggle flags on an
// uplink or create entries outside a DuckOS bridge.
package brportlaunch

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// DefaultSocket is the production listen path.
const DefaultSocket = "/run/duckos-agent/brport-launcher.sock"

// MaxOutputBytes bounds one command's captured output.
const MaxOutputBytes = 256 << 10

// MaxFrameBytes bounds one framed request or response.
const MaxFrameBytes = 4 << 20

// Ops is the closed operation set.
const (
	OpPing       = "ping"
	OpBrportShow = "brport-show" // bridge -j -d link (all ports, read-only)
	OpBrportSet  = "brport-set"  // bridge link set dev <port> <flag> <on|off>
	OpFDBShow    = "fdb-show"    // bridge -j fdb show (read-only)
	OpFDBAdd     = "fdb-add"     // bridge fdb add <mac> dev <port> master static
	OpFDBDel     = "fdb-del"     // bridge fdb del <mac> dev <port> master

	// VXLAN dataplane operations. Every argv is built server-side from
	// the typed request; the launcher only ever execs the fixed
	// ip(8)/bridge(8) binaries and only mutates links it created
	// itself (the ownership journal).
	OpVxlanAdd    = "vxlan-add"    // ip link add <name> type vxlan id <vni> ...
	OpVxlanDel    = "vxlan-del"    // ip link del <name> (owned only)
	OpVxlanAttach = "vxlan-attach" // ip link set <name> master <bridge> (owned only)
	OpVxlanDetach = "vxlan-detach" // ip link set <name> nomaster (owned only)
	OpVxlanFDB    = "vxlan-fdb"    // bridge fdb replace <mac> dev <name> dst <remote> (owned only)
	OpVxlanShow   = "vxlan-show"   // ip -d -j link show dev <name> (read-only)
)

// BrportFlags is the closed flag allow-list for brport-set. The
// flags are the kernel's bridge-port restriction surface (port
// security: locked + mab + static FDB allows; isolation and
// learning control; BPDU guard).
var BrportFlags = map[string]bool{
	"locked":         true,
	"mab":            true,
	"learning":       true,
	"unicast_flood":  true,
	"isolated":       true,
	"guard":          true,
	"hairpin":        true,
	"root_block":     true,
	"proxy_arp":      true,
	"neigh_suppress": true,
}

// Request is one launcher operation.
type Request struct {
	Op    string `json:"op"`
	Port  string `json:"port,omitempty"`
	Flag  string `json:"flag,omitempty"`
	Value string `json:"value,omitempty"`
	MAC   string `json:"mac,omitempty"`
	// VXLAN fields (typed; the server renders the exact argv).
	VxlanName string `json:"vxlanName,omitempty"`
	VNI       int    `json:"vni,omitempty"`
	Local     string `json:"local,omitempty"`
	Remote    string `json:"remote,omitempty"`
	DstPort   int    `json:"dstPort,omitempty"`
	Dev       string `json:"dev,omitempty"`
	MTU       int    `json:"mtu,omitempty"`
	Bridge    string `json:"bridge,omitempty"`
}

// VxlanNamePattern constrains the launcher-created VXLAN devices.
var VxlanNamePattern = regexp.MustCompile(`^vxlan[a-z0-9-]{0,14}$`)

// MaxVNI is the largest valid VXLAN Network Identifier: a VNI is a
// 24-bit field, so the inclusive upper bound is 2^24-1 (16777215),
// exactly what the kernel accepts (CA-005).
const MaxVNI = 1<<24 - 1

// VxlanDefaultPort is the IANA-assigned VXLAN UDP port.
const VxlanDefaultPort = 4789

// validateVxlanLink checks the canonical device shape for the VXLAN ops.
func validateVxlanLink(name string) error {
	if !VxlanNamePattern.MatchString(name) {
		return fmt.Errorf("vxlan device name %q is not canonical (vxlan[a-z0-9-]*)", name)
	}
	return nil
}

// validateVxlanAdd validates the typed creation request without
// touching the kernel: VNI range, endpoint addresses (v4 or v6), port
// and MTU bounds. The remote endpoint is optional (learning mode).
func validateVxlanAdd(r Request) error {
	if err := validateVxlanLink(r.VxlanName); err != nil {
		return err
	}
	if r.VNI < 1 || r.VNI > MaxVNI {
		return fmt.Errorf("vxlan-add: VNI %d is outside 1..%d", r.VNI, MaxVNI)
	}
	if r.Local == "" {
		return errors.New("vxlan-add: local endpoint is required")
	}
	local, err := netip.ParseAddr(r.Local)
	if err != nil {
		return fmt.Errorf("vxlan-add: local endpoint is not an IP: %v", err)
	}
	if r.Remote != "" {
		remote, err := netip.ParseAddr(r.Remote)
		if err != nil {
			return fmt.Errorf("vxlan-add: remote endpoint is not an IP: %v", err)
		}
		if remote.Is4() != local.Is4() {
			return errors.New("vxlan-add: local and remote endpoints must be the same address family")
		}
		if remote == local {
			return errors.New("vxlan-add: remote endpoint equals the local endpoint")
		}
	}
	if r.DstPort != 0 && (r.DstPort < 1 || r.DstPort > 65535) {
		return errors.New("vxlan-add: dstport must be 1..65535")
	}
	if !ifacePattern.MatchString(r.Dev) {
		return errors.New("vxlan-add: underlay device must be a canonical name")
	}
	if r.MTU != 0 && (r.MTU < 1280 || r.MTU > 9000) {
		return errors.New("vxlan-add: mtu must be 1280..9000")
	}
	return nil
}

// Response is the bounded command outcome.
type Response struct {
	OK     bool   `json:"ok"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

var ifacePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,14}$`)

var macPattern = regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)

// NormalizeMAC lowercases a validated MAC.
func NormalizeMAC(mac string) (string, error) {
	if !macPattern.MatchString(mac) {
		return "", errors.New("mac is not canonical (xx:xx:xx:xx:xx:xx)")
	}
	return strings.ToLower(mac), nil
}

// ExecStep is one launcher command: a fixed binary plus the exact
// argv rendered server-side from the typed request.
type ExecStep struct {
	Binary string   `json:"binary"` // "bridge" | "ip"
	Args   []string `json:"args"`
}

// ValidateRequest enforces the operation allowlist server-side. The
// client validates too; the launcher never trusts the wire. The
// returned steps carry the fixed binary and the exact argv.
func ValidateRequest(r Request) ([]ExecStep, error) {
	switch r.Op {
	case OpPing:
		return nil, nil
	case OpBrportShow:
		return steps("bridge", [][]string{{"-j", "-d", "link"}}), nil
	case OpFDBShow:
		return steps("bridge", [][]string{{"-j", "fdb", "show"}}), nil
	case OpBrportSet:
		if !ifacePattern.MatchString(r.Port) {
			return nil, errors.New("brport-set needs a canonical port name")
		}
		if !BrportFlags[r.Flag] {
			return nil, fmt.Errorf("flag %q is outside the managed set", r.Flag)
		}
		if r.Value != "on" && r.Value != "off" {
			return nil, errors.New("brport-set value must be on|off")
		}
		return steps("bridge", [][]string{{"link", "set", "dev", r.Port, r.Flag, r.Value}}), nil
	case OpFDBAdd:
		mac, err := NormalizeMAC(r.MAC)
		if err != nil {
			return nil, err
		}
		if !ifacePattern.MatchString(r.Port) {
			return nil, errors.New("fdb-add needs a canonical port name")
		}
		return steps("bridge", [][]string{{"fdb", "add", mac, "dev", r.Port, "master", "static"}}), nil
	case OpFDBDel:
		mac, err := NormalizeMAC(r.MAC)
		if err != nil {
			return nil, err
		}
		if !ifacePattern.MatchString(r.Port) {
			return nil, errors.New("fdb-del needs a canonical port name")
		}
		return steps("bridge", [][]string{{"fdb", "del", mac, "dev", r.Port, "master"}}), nil
	case OpVxlanAdd:
		if err := validateVxlanAdd(r); err != nil {
			return nil, err
		}
		dstPort := r.DstPort
		if dstPort == 0 {
			dstPort = VxlanDefaultPort
		}
		// MTU is a plain link attribute and must precede the type
		// clause: `ip link add NAME mtu X type vxlan ...`.
		add := []string{"link", "add", r.VxlanName}
		if r.MTU != 0 {
			add = append(add, "mtu", strconv.Itoa(r.MTU))
		}
		add = append(add, "type", "vxlan", "id", strconv.Itoa(r.VNI),
			"local", r.Local, "dstport", strconv.Itoa(dstPort))
		if r.Remote != "" {
			add = append(add, "remote", r.Remote)
		}
		add = append(add, "dev", r.Dev)
		return []ExecStep{
			{Binary: "ip", Args: add},
			{Binary: "ip", Args: []string{"link", "set", r.VxlanName, "up"}},
		}, nil
	case OpVxlanDel:
		if err := validateVxlanLink(r.VxlanName); err != nil {
			return nil, err
		}
		return steps("ip", [][]string{{"link", "del", r.VxlanName}}), nil
	case OpVxlanAttach:
		if err := validateVxlanLink(r.VxlanName); err != nil {
			return nil, err
		}
		if !ifacePattern.MatchString(r.Bridge) {
			return nil, errors.New("vxlan-attach needs a canonical bridge name")
		}
		return steps("ip", [][]string{{"link", "set", r.VxlanName, "master", r.Bridge}}), nil
	case OpVxlanDetach:
		if err := validateVxlanLink(r.VxlanName); err != nil {
			return nil, err
		}
		return steps("ip", [][]string{{"link", "set", r.VxlanName, "nomaster"}}), nil
	case OpVxlanFDB:
		if err := validateVxlanLink(r.VxlanName); err != nil {
			return nil, err
		}
		mac, err := NormalizeMAC(r.MAC)
		if err != nil {
			return nil, err
		}
		if r.Remote == "" {
			return nil, errors.New("vxlan-fdb needs the remote VTEP address")
		}
		if _, err := netip.ParseAddr(r.Remote); err != nil {
			return nil, fmt.Errorf("vxlan-fdb: remote VTEP is not an IP: %v", err)
		}
		// Multicast/all-zeros entries cannot be "replace"d (the kernel
		// refuses); "append" is the legal verb for non-unicast
		// destinations.
		verb := "replace"
		if strings.HasPrefix(strings.ToLower(mac), "0") || strings.HasPrefix(strings.ToLower(mac), "01:00:5e") || strings.HasPrefix(strings.ToLower(mac), "33:33") {
			verb = "append"
		}
		allZero, _ := regexp.MatchString(`^0{2}(:0{2}){5}$`, mac)
		_ = allZero
		if mac == "00:00:00:00:00:00" {
			verb = "append"
		}
		return steps("bridge", [][]string{{"fdb", verb, mac, "dev", r.VxlanName, "dst", r.Remote}}), nil
	case OpVxlanShow:
		if err := validateVxlanLink(r.VxlanName); err != nil {
			return nil, err
		}
		return steps("ip", [][]string{{"-d", "-j", "link", "show", "dev", r.VxlanName}}), nil
	default:
		return nil, fmt.Errorf("unknown operation %q", r.Op)
	}
}

// steps wraps bridge/ip command tails into exec steps.
func steps(binary string, tails [][]string) []ExecStep {
	out := make([]ExecStep, 0, len(tails))
	for _, tail := range tails {
		out = append(out, ExecStep{Binary: binary, Args: tail})
	}
	return out
}

// EncodeFrame writes one length-prefixed JSON frame.
func EncodeFrame(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(data) > MaxFrameBytes {
		return errors.New("brportlaunch: frame exceeds bound")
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
		return errors.New("brportlaunch: frame length out of bounds")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}
