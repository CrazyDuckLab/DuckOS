// dns_bindability.go: the preflight bindability probe for the DNS/DHCP
// service (live witness: a foreign distro dnsmasq.service occupied :53
// on duck-lab-a; the apply passed preflight, the artifact swapped, and
// the unit's start failed on the bind conflict — the rollback then
// reported "local recovery required" for an entirely external cause).
// The bindability refusal happens BEFORE any effect, names the port and
// the occupying process, and never touches the foreign service.
package network

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// dnsBindabilityCheckFn validates that the service ports the candidate
// needs are free (or already owned by our unit) before any host effect.
type dnsBindabilityCheckFn func(ctx context.Context, candidate Config) error

// CheckDNSMasqBindability probes the host listening state for the ports
// the candidate's dnsmasq configuration would bind: :53 for the DNS
// forwarder (always rendered for a managed LAN) and :67 for DHCP when
// the candidate carries any dhcp-range. A foreign listener on a needed
// port — one that is not our duck-dnsmasq unit — refuses the apply.
func CheckDNSMasqBindability(ctx context.Context, candidate Config) error {
	return checkDNSMasqBindability(ctx, candidate, probeListeners)
}

func checkDNSMasqBindability(ctx context.Context, candidate Config, probe func(ctx context.Context) ([]listenerRow, error)) error {
	if !hostProbeAvailable() {
		return nil // the probe is a privileged Linux host check
	}
	plan, err := Render(candidate)
	if err != nil {
		return err
	}
	if plan.DNSMasq == "" {
		return nil // no serving configuration — nothing to bind
	}
	needUDP := map[int]bool{53: true}
	if strings.Contains(plan.DNSMasq, "dhcp-range=") {
		needUDP[67] = true
	}
	rows, err := probe(ctx)
	if err != nil {
		// A probe that cannot run is not a refusal: the syntax check and
		// the converge path still guard the swap. Refusing here on a
		// broken probe would block every apply on a host without ss.
		return nil
	}
	for _, r := range rows {
		if r.proto != "udp" {
			continue
		}
		if !needUDP[r.port] {
			continue
		}
		if isOwnedDNSMasq(r) {
			continue // our own unit already holds the port
		}
		return fmt.Errorf("candidate requires UDP :%d but a foreign listener holds it (%s) — stop the foreign service or free the port before applying", r.port, r.process)
	}
	return nil
}

type listenerRow struct {
	proto   string
	port    int
	process string
	pid     string
}

// isOwnedDNSMasq reports whether the listener belongs to the managed
// duck-dnsmasq unit: the process is dnsmasq AND our unit is active.
// An UNATTRIBUTABLE listener (empty process — ss drops the users
// section when it cannot read another-user processes; the Agent runs
// zero-capability) is owned when the managed unit is active: the only
// dnsmasq the product launches is duck-dnsmasq, and a foreign
// dnsmasq.service would keep the unit inactive. A foreign dnsmasq
// (the distro's dnsmasq.service) is NOT owned even though the binary
// name matches — the unit state decides.
func isOwnedDNSMasq(r listenerRow) bool {
	if r.process != "" && !strings.Contains(r.process, "dnsmasq") {
		return false
	}
	return unitActive("duck-dnsmasq.service")
}

// hostProbeAvailable guards the privileged Linux host probe; tests
// seam it to exercise the refusal logic on any platform.
var hostProbeAvailable = func() bool {
	return runtime.GOOS == "linux" && os.Geteuid() == 0
}

// unitActiveReal is the production probe; tests seam unitActive.
func unitActiveReal(unit string) bool {
	cmd := exec.Command("/usr/bin/systemctl", "--no-pager", "--no-ask-password", "is-active", unit)
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "active"
}

// unitActive is the seam the tests override.
var unitActive = unitActiveReal

// probeListeners runs `ss -H -lunp` and parses the listening rows.
// The probe seams through runProbe for tests.
var runProbe = func(ctx context.Context, args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ssPath := "/usr/sbin/ss"
	if _, err := os.Stat(ssPath); err != nil {
		if alt, err2 := exec.LookPath("ss"); err2 == nil {
			ssPath = alt // Debian ships iproute2's ss in /usr/bin
		} else {
			return nil, err // the original "not executable" error
		}
	}
	cmd := exec.CommandContext(ctx, ssPath, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin", "LANG=C", "LC_ALL=C"}
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return out, nil
}

func probeListeners(ctx context.Context) ([]listenerRow, error) {
	raw, err := runProbe(ctx, []string{"-H", "-lunp"})
	if err != nil {
		return nil, err
	}
	var out []listenerRow
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		// ss -H -lunp layouts differ across iproute2 versions: some
		// carry the State column (7 tokens: udp UNCONN 0 0 local peer
		// users), some drop it for listening datagram sockets (6 tokens,
		// the Debian 13 layout — live witness on both guests). The
		// LOCAL endpoint is the first field whose suffix after the last
		// ':' is a numeric port: the peer column (0.0.0.0:* / [::]:*)
		// fails that test, and the users column comes after, so the
		// first hit is the local endpoint regardless of the layout.
		// ss -H -lunp rows on Debian start with the STATE token
		// (UNCONN / LISTEN) — no Netid column (live witness on both
		// guests). Accept state-led rows; the local scan below finds
		// the endpoint and the users column carries the process.
		if len(fields) < 4 {
			continue
		}
		port := 0
		for _, candidate := range fields[1:] {
			if strings.HasPrefix(candidate, "users:") {
				break
			}
			idx := strings.LastIndex(candidate, ":")
			if idx < 0 {
				continue
			}
			suffix := candidate[idx+1:]
			port = 0
			valid := suffix != ""
			for _, c := range suffix {
				if c < '0' || c > '9' {
					valid = false
					break
				}
				port = port*10 + int(c-'0')
			}
			if valid && port > 0 {
				break
			}
			port = 0
		}
		if port == 0 {
			continue
		}
		row := listenerRow{proto: "udp", port: port}
		usersField := ""
		for _, f := range fields {
			if strings.HasPrefix(f, "users:") {
				usersField = f
				break
			}
		}
		if usersField != "" {
			users := usersField
			if i := strings.Index(users, "pid="); i >= 0 {
				end := strings.Index(users[i:], ",")
				if end < 0 {
					end = len(users[i:])
				}
				row.pid = users[i+4 : i+end]
			}
			// Debian's ss wraps the users list in double parens:
			// users:(("dnsmasq",pid=700,fd=5)). The process name
			// starts after the first `("` sequence in either layout.
			nameStart := -1
			for _, marker := range []string{`"(`, `(("`} {
				if i := strings.Index(users, marker); i >= 0 {
					nameStart = i + len(marker)
					break
				}
			}
			// Debian quotes the process name INSIDE the paren group:
			// users:(("dnsmasq",pid=700,fd=5)) — the name starts right
			// after the marker's opening quote, so strip any leading
			// quote characters before reading to the closing one.
			for nameStart >= 0 && nameStart < len(users) && users[nameStart] == '"' {
				nameStart++
			}
			if nameStart >= 0 {
				nameEnd := strings.Index(users[nameStart:], `"`)
				if nameEnd >= 0 {
					row.process = users[nameStart : nameStart+nameEnd]
				}
			}
		}
		out = append(out, row)
	}
	return out, nil
}
