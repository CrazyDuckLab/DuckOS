//go:build linux

package integration

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

func reacceptDNSListener(t *testing.T, ns, protocol, bind, port, marker string) {
	t.Helper()
	ready := marker + ".ready"
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	script := `import socket,sys
proto,bind,port,marker,ready=sys.argv[1:]
s=socket.socket(socket.AF_INET6,socket.SOCK_DGRAM if proto=='udp' else socket.SOCK_STREAM)
s.setsockopt(socket.IPPROTO_IPV6,socket.IPV6_V6ONLY,1)
s.bind((bind,int(port)))
if proto=='tcp': s.listen(8)
open(ready,'w').write('ready')
while True:
 if proto=='udp': data,peer=s.recvfrom(4096)
 else:
  c,peer=s.accept(); c.settimeout(2)
  try: data=c.recv(4096)
  except socket.timeout: data=b''
  c.close()
 if data:
  with open(marker,'ab') as f: f.write(data)
`
	cmd := exec.CommandContext(ctx, "ip", "netns", "exec", ns, "python3", "-u", "-c", script, protocol, bind, port, marker, ready)
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = cmd.Wait() })
	waitForMarker(t, ready, "IPv6 listener readiness")
}
func reacceptSend6(t *testing.T, ns, protocol, dest, port string) {
	t.Helper()
	script := `import socket,sys
proto,host,port=sys.argv[1:]
s=socket.socket(socket.AF_INET6,socket.SOCK_DGRAM if proto=='udp' else socket.SOCK_STREAM)
s.settimeout(2)
if proto=='udp': s.sendto(b'ipv6-dns-oracle',(host,int(port)))
else: s.connect((host,int(port))); s.sendall(b'ipv6-dns-oracle')
s.close()
`
	cmd := exec.Command("ip", "netns", "exec", ns, "python3", "-c", script, protocol, dest, port)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("IPv6 send failed: %v %s", err, out)
	}
}
func TestReacceptIPv6DNSRedirectAndDoTRefusal(t *testing.T) {
	for _, tool := range []string{"ip", "nft", "python3", "nc"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	client, router, wan := "duckos-dns6-c", "duckos-dns6-r", "duckos-dns6-w"
	dir := t.TempDir()
	withNetnsChain(t, client, router, wan, func() {
		for _, v := range []struct{ ns, dev, addr string }{{client, "duckos-dns-v0", "2001:db8:20::2/64"}, {router, "duckos-dns-v1", "2001:db8:20::1/64"}, {router, "duckos-dns-v2", "2001:db8:21::1/64"}, {wan, "duckos-dns-v3", "2001:db8:21::2/64"}} {
			mustRunIn(t, v.ns, "ip", "-6", "addr", "add", v.addr, "dev", v.dev, "nodad")
		}
		mustRunIn(t, client, "ip", "-6", "route", "add", "default", "via", "2001:db8:20::1")
		mustRunIn(t, wan, "ip", "-6", "route", "add", "default", "via", "2001:db8:21::1")
		mustRunIn(t, router, "sysctl", "-q", "-w", "net.ipv6.conf.all.forwarding=1")
		for _, proto := range []string{"udp", "tcp"} {
			reacceptDNSListener(t, router, proto, "::", "53", filepath.Join(dir, "router-"+proto))
			reacceptDNSListener(t, wan, proto, "::", "53", filepath.Join(dir, "wan-"+proto))
			reacceptSend6(t, client, proto, "2001:db8:21::2", "53")
			waitForMarker(t, filepath.Join(dir, "wan-"+proto), "positive IPv6 WAN DNS baseline")
		}
		reacceptDNSListener(t, wan, "tcp", "::", "853", filepath.Join(dir, "dot"))
		reacceptSend6(t, client, "tcp", "2001:db8:21::2", "853")
		waitForMarker(t, filepath.Join(dir, "dot"), "positive IPv6 DoT baseline")
		beforeUDP, beforeTCP := markerSize(filepath.Join(dir, "wan-udp")), markerSize(filepath.Join(dir, "wan-tcp"))
		config := network.Config{Version: 1, Interfaces: []network.Interface{
			{ID: "inside", Name: "duckos-dns-v1", Role: "lan", Kind: "physical", MTU: 1500, Addresses: []string{"10.99.20.1/30", "2001:db8:20::1/64"}, DHCPClient: "none", Management: true},
			{ID: "uplink", Name: "duckos-dns-v2", Role: "wan", Kind: "physical", MTU: 1500, Addresses: []string{"10.99.21.1/30", "2001:db8:21::1/64"}, DHCPClient: "none"},
		}, DNS: network.DNS{Upstreams: []string{"2001:db8:21::2"}, LeakProtection: &network.LeakProtection{Mode: network.LeakProtectionRedirect}}, Firewall: network.Firewall{Rules: []network.Rule{{ID: "internet", From: "inside", To: "uplink", Protocol: "any", Action: "accept"}}}}
		plan, err := network.Render(config)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("ip", "netns", "exec", router, "nft", "-f", "-")
		cmd.Stdin = strings.NewReader(plan.NFTables)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("production IPv6 nft config: %v %s", err, out)
		}
		for _, proto := range []string{"udp", "tcp"} {
			reacceptSend6(t, client, proto, "2001:db8:21::2", "53")
			waitForMarker(t, filepath.Join(dir, "router-"+proto), "redirected IPv6 DNS")
		}
		if markerSize(filepath.Join(dir, "wan-udp")) != beforeUDP || markerSize(filepath.Join(dir, "wan-tcp")) != beforeTCP {
			t.Fatal("IPv6 DNS escaped to WAN resolver")
		}
		probe := exec.Command("ip", "netns", "exec", client, "nc", "-6", "-z", "-w", "2", "2001:db8:21::2", "853")
		if probe.Run() == nil {
			t.Fatal("IPv6 DoT escaped forward refusal")
		}
	})
}
