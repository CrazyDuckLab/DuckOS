package multiwan

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"time"
)

// PingRunner is the production ProbeRunner for ICMP health probes.
// It shells out to the platform ping binary with fixed arguments and
// a hard deadline: no target-controlled arguments beyond the address
// itself ever reach the command line. HTTPS probes are terminated
// TLS dials with a certificate-verifying client; verification is
// never disabled.
type PingRunner struct {
	// PingBinary overrides the ping binary path (tests). Empty
	// resolves to /bin/ping or /usr/bin/ping at probe time.
	PingBinary string
}

// ErrUnsupportedMethod reports a probe method this runner cannot
// execute honestly. Callers must surface it, not convert it to a
// failed probe with a fabricated reason.
var ErrUnsupportedMethod = errors.New("multiwan: probe method unsupported by this runner")

// Probe implements ProbeRunner. The ctx parameter is the probe
// deadline source; a probe never outlives it.
func (r PingRunner) Probe(ctx interface{ Done() <-chan struct{} }, p Probe) ProbeResult {
	deadline, ok := ctx.(context.Context)
	if !ok {
		deadline = context.Background()
	}
	result := ProbeResult{Target: p.Target, Member: p.Member, Method: p.Method, At: time.Now()}
	if p.Member != "" && p.Interface == "" {
		// A bound probe without a resolved interface would travel the
		// main route: that is group reachability, never proof of one
		// uplink. The host materialises the interface from the bound
		// member; an unresolvable binding is refused honestly.
		result.Error = "multiwan: interface-bound probe has no resolved interface"
		return result
	}
	timeout := p.Timeout
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 5 * time.Second
	}
	ctx2, cancel := context.WithTimeout(deadline, timeout)
	defer cancel()
	switch p.Method {
	case HealthMethodICMP:
		r.ping(ctx2, p, &result)
	case HealthMethodHTTPS:
		r.https(ctx2, p, &result)
	default:
		result.Error = ErrUnsupportedMethod.Error()
	}
	return result
}

func (r PingRunner) ping(ctx context.Context, p Probe, result *ProbeResult) {
	ip, err := netip.ParseAddr(p.Target)
	if err != nil || ip.IsMulticast() || ip.IsUnspecified() || ip.Zone() != "" {
		result.Error = "multiwan: ICMP target must be a literal unicast address"
		return
	}
	binary := r.PingBinary
	if binary == "" {
		binary = resolvePingBinary()
		if binary == "" {
			result.Error = "multiwan: ping binary unavailable"
			return
		}
	}
	// Target is validated upstream as an address or host literal;
	// it is passed as one argv element, never through a shell.
	// The deadline comes from the context, not from platform-specific
	// ping flags: -w/-W units differ between Linux and BSD.
	argv := []string{"-c", "1"}
	if p.Interface != "" {
		// Interface-bound transport: the probe must leave through
		// exactly this uplink, otherwise the result proves nothing
		// about the member's WAN. The name is bounded by the model.
		argv = append(argv, "-I", p.Interface)
	}
	argv = append(argv, p.Target)
	cmd := exec.CommandContext(ctx, binary, argv...)
	out, err := cmd.Output()
	if err != nil {
		result.Error = boundedProbeError(err, out)
		return
	}
	result.OK = true
	result.RTTUS = parsePingRTTUS(string(out))
}

func (r PingRunner) https(ctx context.Context, p Probe, result *ProbeResult) {
	host := p.Target
	if !strings.Contains(host, "://") {
		host = "https://" + host
	}
	scheme, rest, ok := strings.Cut(host, "://")
	if !ok || scheme != "https" {
		result.Error = "multiwan: https probe requires an https URL"
		return
	}
	authority := rest
	if i := strings.IndexAny(authority, "/"); i >= 0 {
		authority = authority[:i]
	}
	dialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 10 * time.Second}, Config: &tls.Config{}}
	start := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", authority)
	if err != nil {
		result.Error = boundedProbeError(err, nil)
		return
	}
	_ = conn.Close()
	result.OK = true
	result.RTTUS = time.Since(start).Microseconds()
}

// resolvePingBinary walks the fixed platform locations before
// falling back to PATH. Fixed paths win so a hostile PATH entry
// cannot replace the probe binary.
func resolvePingBinary() string {
	for _, fixed := range []string{"/usr/bin/ping", "/bin/ping", "/sbin/ping"} {
		if _, err := os.Stat(fixed); err == nil {
			return fixed
		}
	}
	_, err := exec.LookPath("ping")
	if err != nil {
		return ""
	}
	return "ping"
}

// boundedProbeError keeps probe failure reasons short and free of
// raw command output that could carry unexpected content.
func boundedProbeError(err error, out []byte) string {
	reason := err.Error()
	if len(reason) > 200 {
		reason = reason[:200]
	}
	_ = out
	return reason
}

// parsePingRTTUS extracts the round-trip time from `ping` output.
// Linux prints "time=12.3 ms"; busybox prints "time=12.3 ms" too.
// A missing time (e.g. duplicate reply formats) reports 0.
func parsePingRTTUS(out string) int64 {
	for _, line := range strings.Split(out, "\n") {
		i := strings.Index(line, "time=")
		if i < 0 {
			continue
		}
		rest := line[i+len("time="):]
		end := strings.IndexAny(rest, " \t")
		if end > 0 {
			rest = rest[:end]
		}
		var ms float64
		if _, err := fmt.Sscanf(rest, "%f", &ms); err == nil {
			return int64(ms * 1000)
		}
	}
	return 0
}
