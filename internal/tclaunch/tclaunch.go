// Package tclaunch is the scoped privileged tc launcher: a tiny
// root-side daemon (CAP_NET_ADMIN only) that executes allow-listed
// tc(8) invocations on behalf of the zero-capability Agent over a
// SO_PEERCRED-gated Unix socket, mirroring the nft and route
// launcher architecture.
//
// The allowlist is closed: qdisc/class/filter mutations addressed
// through an owned qdisc handle and read-only observation. The main
// rule of the boundary is that the Agent may only shape traffic on
// interfaces it owns with qdiscs it created; every argv element is
// re-validated server-side and interface names are bounded.
package tclaunch

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
)

// DefaultSocket is the production listen path.
const DefaultSocket = "/run/duckos-agent/tc-launcher.sock"

// MaxFrameBytes bounds one framed request or response.
const MaxFrameBytes = 1 << 20

// MaxOutputBytes bounds one command's captured output.
const MaxOutputBytes = 256 << 10

// Ops is the closed operation set.
const (
	OpPing      = "ping"
	OpMutate    = "mutate"  // bounded qdisc/class/filter mutation batch
	OpObserve   = "observe" // read-only qdisc/class/filter listing
	OpLinkCheck = "link"    // verify an interface exists
)

// Request is one launcher operation. Args is the pre-validated argv
// tail; the server re-validates every element.
type Request struct {
	Op   string   `json:"op"`
	Link string   `json:"link,omitempty"`
	Args []string `json:"args,omitempty"`
}

// Response is the bounded command outcome.
type Response struct {
	OK     bool   `json:"ok"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

var (
	argPattern  = regexp.MustCompile(`^[\x21-\x7e]{1,64}$`)
	linkPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,14}$`)
	// handlePattern admits only root/ingress or an owned hex handle —
	// plus the kernel's "0:" (the default root on an adopted link; the
	// server guard pairs it with the kernel-default kinds before any
	// mutation is allowed to touch it).
	// under 1: (100:..1ff:) — the DuckOS-owned qdisc numbering the
	// renderer produces. Main-table qdiscs are unreachable.
	handlePattern    = regexp.MustCompile(`^(0:|1:|1[0-9a-f]{2}:)$`)
	bandwidthPattern = regexp.MustCompile(`^[1-9][0-9]{0,8}(kbit|mbit|gbit)$`)
	kindPattern      = regexp.MustCompile(`^(qdisc|class|filter)$`)
)

// ValidateRequest enforces the operation allowlist server-side.
func ValidateRequest(r Request) ([][]string, error) {
	switch r.Op {
	case OpPing:
		return nil, nil
	case OpLinkCheck:
		if !linkPattern.MatchString(r.Link) {
			return nil, errors.New("tclaunch: link name is not canonical")
		}
		return [][]string{{"link", "show", "dev", r.Link}}, nil
	case OpObserve:
		if !linkPattern.MatchString(r.Link) {
			return nil, errors.New("tclaunch: link name is not canonical")
		}
		cmds := make([][]string, 0, 3)
		for _, kind := range []string{"qdisc", "class", "filter"} {
			cmds = append(cmds, []string{"-j", kind, "show", "dev", r.Link})
		}
		return cmds, nil
	case OpMutate:
		if len(r.Args) == 0 || len(r.Args) > 64 {
			return nil, errors.New("tclaunch: mutation argv out of bounds")
		}
		// Each command starts with a bounded kind and, where the
		// verb addresses a handle, that handle must be owned.
		kind := r.Args[0]
		if !kindPattern.MatchString(kind) {
			return nil, fmt.Errorf("tclaunch: kind %q is not canonical", kind)
		}
		for _, a := range r.Args {
			if !argPattern.MatchString(a) {
				return nil, fmt.Errorf("tclaunch: argument %q is not canonical", a)
			}
		}
		// The argv arrives without the leading "tc" (the ExecRunner
		// sends argv[1:] to the binary) — indices below are tc-args.
		if kind != "qdisc" || len(r.Args) < 5 || r.Args[2] != "dev" || !linkPattern.MatchString(r.Args[3]) || r.Args[4] != "root" {
			return nil, errors.New("tclaunch: only an explicitly owned root qdisc mutation is supported")
		}
		switch r.Args[1] {
		case "del":
			// Two canonical tails: the explicit owned-handle del
			// ("root handle 1:") and the plain root del for the
			// kernel-default admission (the server guard admits only
			// the kernel-default kinds there; tc itself refuses a
			// "handle 0:" deletion — live witness).
			switch len(r.Args) {
			case 5:
			case 7:
				if r.Args[5] != "handle" || !handlePattern.MatchString(r.Args[6]) {
					return nil, errors.New("tclaunch: handle is outside the owned numbering")
				}
			default:
				return nil, errors.New("tclaunch: delete tail is not canonical")
			}
		case "add", "replace", "change":
			if len(r.Args) < 7 || r.Args[5] != "handle" {
				return nil, errors.New("tclaunch: only an explicitly owned root qdisc mutation is supported")
			}
			if !handlePattern.MatchString(r.Args[6]) {
				return nil, errors.New("tclaunch: handle is outside the owned numbering")
			}
			if err := validateQdiscOptions(r.Args[7:]); err != nil {
				return nil, err
			}
		default:
			return nil, errors.New("tclaunch: mutation verb is not canonical")
		}
		return [][]string{r.Args}, nil
	default:
		return nil, fmt.Errorf("tclaunch: unknown operation %q", r.Op)
	}
}

// EncodeFrame writes one length-prefixed JSON frame.
func EncodeFrame(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(data) > MaxFrameBytes {
		return errors.New("tclaunch: frame exceeds bound")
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
		return errors.New("tclaunch: frame length out of bounds")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// No program, action, external file, arbitrary qdisc kind or nested command
// can cross the privileged boundary. Classes/filters require a separate
// qualified grammar; CAKE and fq_codel are classless qdiscs.
func validateQdiscOptions(args []string) error {
	if len(args) == 0 || (args[0] != "cake" && args[0] != "fq_codel") {
		return errors.New("tclaunch: unsupported qdisc algorithm")
	}
	algorithm := args[0]
	seen := map[string]bool{}
	for i := 1; i < len(args); i++ {
		key := args[i]
		if seen[key] {
			return errors.New("tclaunch: duplicate qdisc option")
		}
		seen[key] = true
		if algorithm == "cake" && (key == "besteffort" || key == "diffserv3" || key == "diffserv4" || key == "diffserv8") {
			if seen["diffserv-mode"] {
				return errors.New("tclaunch: duplicate diffserv mode")
			}
			seen["diffserv-mode"] = true
			continue
		}
		i++
		if i >= len(args) {
			return errors.New("tclaunch: missing qdisc option value")
		}
		value := args[i]
		if algorithm == "cake" && key == "bandwidth" {
			if !bandwidthPattern.MatchString(value) {
				return errors.New("tclaunch: invalid bandwidth")
			}
			continue
		}
		if algorithm == "cake" && (key == "overhead" || key == "mpu") {
			n, err := strconv.ParseUint(value, 10, 16)
			if err != nil || n > 256 {
				return errors.New("tclaunch: invalid packet accounting option")
			}
			continue
		}
		if algorithm == "fq_codel" && (key == "limit" || key == "flows") {
			n, err := strconv.ParseUint(value, 10, 32)
			if err != nil || n == 0 || n > 1<<20 {
				return errors.New("tclaunch: invalid fq_codel bound")
			}
			continue
		}
		return errors.New("tclaunch: qdisc option is outside the scoped allowlist")
	}
	return nil
}
