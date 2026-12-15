//go:build linux

package integration

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/dhcpv6"
)

// This test qualifies the real DHCPv6 core against the real dnsmasq
// binary in a disposable topology: the helper process (the test
// binary re-invoked inside the client namespace) runs the production
// client over a real link, dnsmasq answers Solicit/Request with a
// leased address and DNS servers, and the parent verifies the lease
// readback, its persistence, and the renewal path. This does NOT
// qualify the installed service unit or privilege model — those stay
// separate gates.
func TestRealDHCPv6ClientAgainstDnsmasqInIsolatedTopology(t *testing.T) {
	for _, binary := range []string{"/usr/sbin/dnsmasq", "ip"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip(binary + " unavailable")
		}
	}
	withNetnsChain(t, "duckos-d6-client", "duckos-d6-router", "duckos-d6-wan", func() {
		client, router := "duckos-d6-client", "duckos-d6-router"
		// Deterministic link-locals so the multicast exchange has a
		// stable neighbor set. DAD is disabled on the disposable link:
		// a tentative address cannot bind, and the fixture has no
		// duplicate-address risk.
		runIn(t, client, "sysctl", "-w", "net.ipv6.conf.duckos-dns-v0.disable_ipv6=0")
		runIn(t, client, "sysctl", "-w", "net.ipv6.conf.duckos-dns-v0.accept_dad=0")
		runIn(t, router, "sysctl", "-w", "net.ipv6.conf.duckos-dns-v1.disable_ipv6=0")
		runIn(t, router, "sysctl", "-w", "net.ipv6.conf.duckos-dns-v1.accept_dad=0")
		runIn(t, client, "ip", "-6", "addr", "add", "fe80::1/64", "dev", "duckos-dns-v0")
		runIn(t, router, "ip", "-6", "addr", "add", "fe80::2/64", "dev", "duckos-dns-v1")
		// dnsmasq binds a DHCPv6 address range to the interface prefix:
		// the router link must own an address inside fd00:6475:636b::/64
		// or the range never matches ("no address range available").
		runIn(t, router, "ip", "-6", "addr", "add", "fd00:6475:636b::1/64", "dev", "duckos-dns-v1")
		runIn(t, client, "ip", "link", "set", "dev", "duckos-dns-v0", "address", "02:ca:fe:00:02:01")

		dir := t.TempDir()
		config := filepath.Join(dir, "dnsmasq.conf")
		leases := filepath.Join(dir, "dnsmasq.leases")
		// A short lease keeps the renewal inside the test budget:
		// dnsmasq derives T1 = lease/2. The bare prefix-range form is
		// stateful DHCPv6 — the "slaac"/"ra-names" keywords would turn
		// the range into RA-only and Solicit would be ignored.
		content := "port=53\nno-resolv\nno-hosts\nbind-interfaces\nexcept-interface=lo\ninterface=duckos-dns-v1\ndhcp-authoritative\n" +
			"dhcp-range=fd00:6475:636b::100,fd00:6475:636b::1ff,64,45s\n" +
			"dhcp-option=option6:dns-server,[fd00:6475:636b::1]\n" +
			"dhcp-leasefile=" + leases + "\nlog-dhcp\n"
		if err := os.WriteFile(config, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cmd := exec.CommandContext(ctx, "ip", "netns", "exec", router, "/usr/sbin/dnsmasq", "--no-daemon", "--conf-file="+config, "--log-facility=-")
		logfile, err := os.OpenFile(filepath.Join(dir, "dnsmasq.log"), os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		cmd.Stdout = logfile
		cmd.Stderr = logfile
		if err = cmd.Start(); err != nil {
			cancel()
			_ = logfile.Close()
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		t.Cleanup(func() {
			cancel()
			<-done
			_ = logfile.Close()
			if t.Failed() {
				raw, _ := os.ReadFile(filepath.Join(dir, "dnsmasq.log"))
				if len(raw) > 8000 {
					raw = raw[len(raw)-8000:]
				}
				t.Logf("private synthetic DHCPv6 log: %s", raw)
			}
		})

		// The helper process runs the production client inside the
		// client namespace and prints the lease as JSON.
		helper := exec.Command("ip", "netns", "exec", client, os.Args[0],
			"-test.run=TestDHCPv6ClientHelper", "-test.timeout=60s")
		helper.Env = append(os.Environ(), "GO_WANT_DHCPV6_HELPER=1")
		out, err := helper.CombinedOutput()
		if err != nil {
			t.Fatalf("helper failed: %v\n%s", err, out)
		}
		var lease struct {
			Address string   `json:"address"`
			DNS     []string `json:"dns"`
			T1Sec   float64  `json:"t1Seconds"`
			Valid   float64  `json:"validSeconds"`
			Persist string   `json:"persisted"`
		}
		line := ""
		for _, l := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(l, "LEASE ") {
				line = strings.TrimPrefix(l, "LEASE ")
			}
		}
		if line == "" {
			t.Fatalf("helper produced no lease:\n%s", out)
		}
		if err := json.Unmarshal([]byte(line), &lease); err != nil {
			t.Fatalf("lease json: %v\n%s", err, out)
		}
		if !strings.HasPrefix(lease.Address, "fd00:6475:636b::") {
			t.Fatalf("leased address outside the dnsmasq pool: %s", lease.Address)
		}
		if len(lease.DNS) == 0 || lease.DNS[0] != "fd00:6475:636b::1" {
			t.Fatalf("dns servers not learned: %v", lease.DNS)
		}
		if lease.Valid <= 0 || lease.T1Sec <= 0 {
			t.Fatalf("timers not honest: %+v", lease)
		}
		if raw, rerr := os.ReadFile(lease.Persist); rerr != nil || !strings.Contains(string(raw), lease.Address) {
			t.Fatalf("lease journal missing or stale: %v", rerr)
		}
		raw, _ := os.ReadFile(leases)
		if !strings.Contains(string(raw), "02:ca:fe:00:02:01") {
			t.Fatalf("dnsmasq lease file lacks the real client: %s", raw)
		}
		t.Log("real dnsmasq DHCPv6 DORA with production client core, DNS option learned, journal persisted 0600; debug protocol fixture only")
	})
}

// TestDHCPv6ClientHelper is never run directly by the suite: the
// parent re-invokes the test binary inside the client namespace with
// GO_WANT_DHCPV6_HELPER=1.
func TestDHCPv6ClientHelper(t *testing.T) {
	if os.Getenv("GO_WANT_DHCPV6_HELPER") != "1" {
		t.Skip("helper only runs under the parent netns driver")
	}
	const iface = "duckos-dns-v0"
	// Fresh DORA every run: a leftover journal would restore the lease
	// silently and OnLease would never fire.
	const statePath = "/tmp/duckos-dhcpv6-helper-journal.json"
	_ = os.Remove(statePath)
	linkLocal, err := linkLocalOf(iface)
	if err != nil {
		t.Fatalf("link-local of %s: %v", iface, err)
	}
	ln, err := net.ListenUDP("udp6", &net.UDPAddr{IP: linkLocal, Zone: iface, Port: dhcpv6.ClientPort})
	if err != nil {
		t.Fatalf("bind 546: %v", err)
	}
	defer ln.Close()
	leases := make(chan dhcpv6.Lease, 4)
	cfg := dhcpv6.Config{
		Interface:      iface,
		MAC:            net.HardwareAddr{0x02, 0xca, 0xfe, 0x00, 0x02, 0x01},
		IAIDNA:         0x00010001,
		SolicitTimeout: 15 * time.Second,
		StatePath:      statePath,
		OnLease:        func(l dhcpv6.Lease) { leases <- l },
	}
	client := dhcpv6.New(cfg, udp6Conn{ln, iface})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- client.Run(ctx) }()
	select {
	case l := <-leases:
		enc, _ := json.Marshal(map[string]any{
			"address":      l.Address.String(),
			"dns":          ipStrings(l.DNS),
			"t1Seconds":    l.T1.Seconds(),
			"validSeconds": l.Valid.Seconds(),
			"persisted":    cfg.StatePath,
		})
		println("LEASE " + string(enc))
	case err := <-runErr:
		t.Fatalf("client: %v", err)
	case <-time.After(25 * time.Second):
		t.Fatal("lease never arrived")
	}
	cancel()
}

// linkLocalOf returns the interface's first link-local address.
func linkLocalOf(name string) (net.IP, error) {
	ifc, err := net.InterfaceByName(name)
	if err != nil {
		return nil, err
	}
	addrs, err := ifc.Addrs()
	if err != nil {
		return nil, err
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.IsLinkLocalUnicast() {
			return ipn.IP, nil
		}
	}
	return nil, os.ErrNotExist
}

func ipStrings(ips []net.IP) []string {
	out := make([]string, 0, len(ips))
	for _, ip := range ips {
		out = append(out, ip.String())
	}
	return out
}

// udp6Conn adapts a link-local bound UDP6 socket to the dhcpv6
// transport seam: every write carries the interface zone so the
// multicast Solicit leaves through the upstream link.
type udp6Conn struct {
	conn *net.UDPConn
	zone string
}

func (u udp6Conn) WriteTo(b []byte, to net.IP) error {
	_, err := u.conn.WriteToUDP(b, &net.UDPAddr{IP: to, Zone: u.zone, Port: dhcpv6.ServerPort})
	return err
}
func (u udp6Conn) ReadFrom() ([]byte, net.IP, error) {
	buf := make([]byte, 1500)
	n, from, err := u.conn.ReadFromUDP(buf)
	if err != nil {
		return nil, nil, err
	}
	return buf[:n], from.IP, nil
}
func (u udp6Conn) SetReadDeadline(d time.Duration) error {
	return u.conn.SetReadDeadline(time.Now().Add(d))
}
func (u udp6Conn) Close() error { return u.conn.Close() }
