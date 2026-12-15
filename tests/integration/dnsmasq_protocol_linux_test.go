//go:build linux

package integration

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This qualifies DHCP/DNS protocol behavior with the real dnsmasq binary in a
// disposable topology. Debug mode deliberately avoids setgroups (forbidden in
// a single-UID user namespace); it does NOT qualify the installed service's UID,
// capabilities, privilege drop or systemd sandbox. Those remain separate gates.
func TestRealDnsmasqDORAAndDNSInIsolatedTopology(t *testing.T) {
	for _, binary := range []string{"/usr/sbin/dnsmasq", "dig", "python3"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip(binary + " unavailable")
		}
	}
	withNetnsChain(t, "duckos-dhcp-client", "duckos-dhcp-router", "duckos-dhcp-wan", func() {
		client, router := "duckos-dhcp-client", "duckos-dhcp-router"
		// The shared routing fixture starts with a /30. This DHCP scope is
		// a /24, including renewals from an actually assigned leased address.
		runIn(t, client, "ip", "addr", "del", "10.99.20.2/30", "dev", "duckos-dns-v0")
		runIn(t, client, "ip", "addr", "add", "10.99.20.2/24", "dev", "duckos-dns-v0")
		runIn(t, router, "ip", "addr", "del", "10.99.20.1/30", "dev", "duckos-dns-v1")
		runIn(t, router, "ip", "addr", "add", "10.99.20.1/24", "dev", "duckos-dns-v1")
		runIn(t, client, "ip", "link", "set", "dev", "duckos-dns-v0", "address", "02:ca:fe:00:01:02")
		dir := t.TempDir()
		config := filepath.Join(dir, "dnsmasq.conf")
		leases := filepath.Join(dir, "leases")
		content := "port=53\nno-resolv\nno-hosts\nbind-interfaces\ninterface=duckos-dns-v1\nexcept-interface=lo\nlisten-address=10.99.20.1\naddress=/fixed.fixture.test/10.99.20.42\ndomain=fixture.test\ndhcp-authoritative\ndhcp-range=10.99.20.50,10.99.20.99,255.255.255.0,2m\ndhcp-option=3,10.99.20.1\ndhcp-option=6,10.99.20.1\ndhcp-leasefile=" + leases + "\nlog-dhcp\nlog-queries\n"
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
				t.Logf("private synthetic DHCP/DNS log: %s", raw)
			}
		})
		deadline := time.Now().Add(3 * time.Second)
		for {
			out, err := exec.Command("ip", "netns", "exec", client, "dig", "@10.99.20.1", "+time=1", "+tries=1", "+short", "fixed.fixture.test").CombinedOutput()
			if err == nil && strings.Contains(string(out), "10.99.20.42") {
				break
			}
			select {
			case <-done:
				t.Fatal("dnsmasq exited before readiness")
			default:
			}
			if time.Now().After(deadline) {
				t.Fatal("DNS never became ready", string(out))
			}
			time.Sleep(20 * time.Millisecond)
		}
		// UDP and TCP use the real resolver, with no configured external upstream.
		for _, transport := range []string{"+notcp", "+tcp"} {
			out := runIn(t, client, "dig", "@10.99.20.1", transport, "+short", "fixed.fixture.test")
			if strings.TrimSpace(out) != "10.99.20.42" {
				t.Fatal("DNS transport did not return owned record", transport, out)
			}
		}
		unknown := runIn(t, client, "dig", "@10.99.20.1", "+time=1", "+tries=1", "unknown.fixture.test")
		if !strings.Contains(unknown, "status: REFUSED") && !strings.Contains(unknown, "status: NXDOMAIN") {
			t.Fatal("unknown name did not fail without fallback", unknown)
		}
		script := `import socket,struct,secrets,subprocess
mac=bytes.fromhex('02cafe000102')
xid=secrets.randbits(32)
magic=bytes.fromhex('63825363')
def option(k,v):return bytes([k,len(v)])+v
def request(kind,ci='0.0.0.0',extra=b'',broadcast=True):
 header=struct.pack('!BBBBIHH4s4s4s4s16s64s128s',1,1,6,0,xid,0,0x8000 if broadcast else 0,socket.inet_aton(ci),bytes(4),bytes(4),bytes(4),mac+bytes(10),bytes(64),bytes(128))
 return header+magic+option(53,bytes([kind]))+option(61,b'\x01'+mac)+option(12,b'fixtureclient')+extra+bytes([255])
def receive(sock,want):
 while True:
  data,addr=sock.recvfrom(4096)
  if len(data)<240 or struct.unpack('!I',data[4:8])[0]!=xid or data[0]!=2 or data[28:34]!=mac:continue
  options={};i=240
  while i<len(data):
   code=data[i];i+=1
   if code==255:break
   if code==0:continue
   n=data[i];i+=1;options[code]=data[i:i+n];i+=n
  if options.get(53)==bytes([want]):return socket.inet_ntoa(data[16:20]),options
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1);s.setsockopt(socket.SOL_SOCKET,socket.SO_BROADCAST,1);s.setsockopt(socket.SOL_SOCKET,socket.SO_BINDTODEVICE,b'duckos-dns-v0\x00');s.bind(('0.0.0.0',68));s.settimeout(8)
s.sendto(request(1),('255.255.255.255',67));ip,offer=receive(s,2)
assert ip.startswith('10.99.20.') and 50<=int(ip.split('.')[-1])<=99,ip
server=offer[54];extra=option(50,socket.inet_aton(ip))+option(54,server)
s.sendto(request(3,extra=extra),('255.255.255.255',67));ack_ip,ack=receive(s,5)
assert ack_ip==ip and ack[54]==server and ack[6]==socket.inet_aton('10.99.20.1')
# Move this disposable client from the fixture address to its offered lease.
links=subprocess.check_output(['ip','-j','link','show'],text=True)
import json
iface=next(x['ifname'] for x in json.loads(links) if x['ifname']!='lo')
subprocess.run(['ip','addr','del','10.99.20.2/24','dev',iface],check=True)
subprocess.run(['ip','addr','add',ip+'/24','dev',iface],check=True)
print('DORA-ACK '+ip,flush=True)
xid=(xid+1)&0xffffffff
s.sendto(request(3,ci=ip,broadcast=False),(socket.inet_ntoa(server),67));renew_ip,renew=receive(s,5);s.close()
assert renew_ip==ip
print('DORA+RENEW verified '+ip)
`
		out := runIn(t, client, "python3", "-c", script)
		if !strings.Contains(out, "DORA+RENEW verified 10.99.20.") {
			t.Fatal("DHCP exchange not verified", out)
		}
		raw, err := os.ReadFile(leases)
		if err != nil {
			t.Fatal("durable lease missing", err)
		}
		if !strings.Contains(string(raw), "02:ca:fe:00:01:02") || !strings.Contains(string(raw), "fixtureclient") {
			t.Fatal("lease readback lacks the actual client")
		}
		dynamic := runIn(t, client, "dig", "@10.99.20.1", "+short", "fixtureclient.fixture.test")
		if !strings.Contains(out, strings.TrimSpace(dynamic)) || !strings.HasPrefix(strings.TrimSpace(dynamic), "10.99.20.") {
			t.Fatal("DHCP lease did not reach DNS readback", dynamic)
		}
		t.Log("real dnsmasq DORA, renewal, lease persistence, static/dynamic DNS and no-upstream refusal; debug protocol fixture only")
	})
}
