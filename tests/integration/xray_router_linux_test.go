//go:build linux

package integration

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

func startRouterXray(t *testing.T, ns string, cfg xray.Config, port string) func() {
	t.Helper()
	binary := os.Getenv("DUCKOS_TEST_XRAY")
	if binary == "" {
		binary = "/usr/local/bin/xray"
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var diagnosticConfig map[string]json.RawMessage
	_ = json.Unmarshal(raw, &diagnosticConfig)
	diagnosticConfig["log"] = json.RawMessage(`{"loglevel":"info"}`)
	raw, _ = json.Marshal(diagnosticConfig)
	path := filepath.Join(t.TempDir(), "runtime.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"netns", "exec", ns, "setpriv", "--bounding-set=-all", "--inh-caps=-all", "--ambient-caps=-all", binary, "run", "-c", path}
	check := exec.Command("ip", append(append([]string(nil), args...), "-test")...)
	if err := check.Run(); err != nil {
		t.Fatal("native Xray rejected generated router config", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "ip", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	logFile, logErr := os.OpenFile(path+".log", os.O_CREATE|os.O_WRONLY, 0600)
	if logErr != nil {
		cancel()
		t.Fatal(logErr)
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	t.Cleanup(func() {
		_ = logFile.Close()
		if t.Failed() {
			raw, _ := os.ReadFile(path + ".log")
			t.Logf("synthetic router runtime log: %.1600s", raw)
		}
	})
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("Xray child did not terminate")
			}
		})
	}
	t.Cleanup(stop)
	deadline := time.Now().Add(3 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		select {
		case <-done:
			t.Fatal("Xray router process exited during startup")
		default:
		}
		if exec.Command("ip", "netns", "exec", ns, "nc", "-6", "-z", "-w", "1", "::1", port).Run() == nil {
			ready = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !ready {
		t.Fatal("Xray router listener did not become ready")
	}
	status, err := os.ReadFile("/proc/" + itoa(cmd.Process.Pid) + "/status")
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"CapInh", "CapPrm", "CapEff", "CapBnd", "CapAmb"} {
		if !strings.Contains(string(status), field+":\t0000000000000000") {
			t.Fatal("Xray runtime gained capabilities", field)
		}
	}
	return stop
}
func itoa(n int) string { return strconv.Itoa(n) }

func routerOracleServers(t *testing.T, ns, dir string) {
	t.Helper()
	script := `import socket,sys,threading,struct
root=sys.argv[1]
def mark(file,text):
 with open(root+'/'+file,'a') as f: f.write(text+'\n')
def web():
 s=socket.socket(socket.AF_INET6,socket.SOCK_STREAM);s.setsockopt(socket.IPPROTO_IPV6,socket.IPV6_V6ONLY,0);s.bind(('::',18080));s.listen(16)
 open(root+'/web-ready','w').write('ready')
 while True:
  c,p=s.accept();c.settimeout(2)
  try:
   q=c.recv(4096);body=('router-proxy-oracle peer='+p[0]+' dst='+c.getsockname()[0]).encode()
   c.sendall(b'HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Length: '+str(len(body)).encode()+b'\r\n\r\n'+body)
   mark('web',body.decode())
  except OSError: pass
  c.close()
def dns(proto):
 s=socket.socket(socket.AF_INET6,socket.SOCK_DGRAM if proto=='udp' else socket.SOCK_STREAM);s.setsockopt(socket.IPPROTO_IPV6,socket.IPV6_V6ONLY,0);s.bind(('::',53))
 if proto=='tcp':s.listen(16)
 open(root+'/dns-'+proto+'-ready','w').write('ready')
 while True:
  if proto=='udp':q,p=s.recvfrom(4096);target=s.getsockname()[0];c=None
  else:
   c,p=s.accept();c.settimeout(2);h=c.recv(2)
   if len(h)!=2:c.close();continue
   q=c.recv(struct.unpack('!H',h)[0]);target=c.getsockname()[0]
  if len(q)<12:
   if c:c.close()
   continue
  answer=q[:2]+b'\x81\x80\x00\x01\x00\x01\x00\x00\x00\x00'+q[12:]+b'\xc0\x0c\x00\x01\x00\x01\x00\x00\x00\x05\x00\x04\xc6\x12\x00\x01'
  if proto=='udp':s.sendto(answer,p)
  else:c.sendall(struct.pack('!H',len(answer))+answer);c.close()
  mark('dns-'+proto,'peer='+p[0]+' dst='+target)
for target,args in [(web,()),(dns,('udp',)),(dns,('tcp',))]:threading.Thread(target=target,args=args,daemon=True).start()
threading.Event().wait()
`
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "ip", "netns", "exec", ns, "python3", "-u", "-c", script, dir)
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = cmd.Wait() })
	for _, name := range []string{"web-ready", "dns-tcp-ready", "dns-udp-ready"} {
		waitForMarker(t, filepath.Join(dir, name), "router packet oracle readiness")
	}
}
func routerHTTP(ns, source, dest, host string) (string, bool) {
	script := `import http.client,sys
source,dest,host=sys.argv[1:]
c=http.client.HTTPConnection(dest,18080,timeout=2,source_address=(source,0))
c.request('GET','/',headers={'Host':host,'Connection':'close'})
r=c.getresponse();assert r.status==200
result=r.read();r.close();c.close()
print(result.decode())
`
	out, err := exec.Command("ip", "netns", "exec", ns, "python3", "-c", script, source, dest, host).CombinedOutput()
	return string(out), err == nil && strings.Contains(string(out), "router-proxy-oracle")
}
func routerDNS(ns, source, dest, proto string) bool {
	script := `import socket,struct,sys
source,dest,proto=sys.argv[1:]
s=socket.socket(socket.AF_INET6 if ':' in dest else socket.AF_INET,socket.SOCK_DGRAM if proto=='udp' else socket.SOCK_STREAM);s.settimeout(2);s.bind((source,0))
q=b'\x01\x02\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00\x07service\x07example\x00\x00\x01\x00\x01'
s.connect((dest,53))
if proto=='udp':s.send(q);a=s.recv(4096)
else:
 s.sendall(struct.pack('!H',len(q))+q);h=s.recv(2)
 if len(h)!=2:raise Exception('missing DNS length')
 a=s.recv(struct.unpack('!H',h)[0])
assert a[:2]==q[:2] and a[3]&15==0 and a[-4:]==b'\xc6\x12\x00\x01'
`
	return exec.Command("ip", "netns", "exec", ns, "python3", "-c", script, source, dest, proto).Run() == nil
}
func TestRealXrayRouterTCPAndDNSWithZeroCapabilities(t *testing.T) {
	requireDisposableNetwork(t)
	for _, binary := range []string{"ip", "nft", "python3", "setpriv", "nc", "/usr/local/bin/xray"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip(binary + " unavailable")
		}
	}
	client, router, wan := "duckos-xroute-c", "duckos-xroute-r", "duckos-xroute-w"
	withNetnsChain(t, client, router, wan, func() {
		mustRunIn(t, client, "ip", "addr", "add", "10.99.20.10/32", "dev", "duckos-dns-v0")
		mustRunIn(t, router, "ip", "route", "add", "10.99.20.10/32", "dev", "duckos-dns-v1")
		for _, v := range []struct{ ns, dev, addr string }{{client, "duckos-dns-v0", "2001:db8:20::2/64"}, {client, "duckos-dns-v0", "2001:db8:20::10/128"}, {router, "duckos-dns-v1", "2001:db8:20::1/64"}, {router, "duckos-dns-v2", "2001:db8:21::1/64"}, {wan, "duckos-dns-v3", "2001:db8:21::2/64"}, {wan, "lo", "198.18.0.1/32"}, {wan, "lo", "198.18.0.53/32"}, {wan, "lo", "2001:db8:99::1/128"}} {
			family := "-6"
			if !strings.Contains(v.addr, ":") {
				family = "-4"
			}
			args := []string{family, "addr", "add", v.addr, "dev", v.dev}
			if family == "-6" {
				args = append(args, "nodad")
			}
			mustRunIn(t, v.ns, "ip", args...)
		}
		mustRunIn(t, client, "ip", "-6", "route", "add", "default", "via", "2001:db8:20::1")
		mustRunIn(t, wan, "ip", "-6", "route", "add", "default", "via", "2001:db8:21::1")
		mustRunIn(t, router, "sysctl", "-q", "-w", "net.ipv6.conf.all.forwarding=1")
		oracle := t.TempDir()
		routerOracleServers(t, wan, oracle)
		if _, ok := routerHTTP(client, "10.99.20.2", "198.18.0.1", "proxied.example"); ok {
			t.Fatal("hidden target was reachable without proxy")
		}
		if _, ok := routerHTTP(client, "10.99.20.10", "10.99.21.2", "direct.example"); !ok {
			t.Fatal("direct path positive baseline failed")
		}
		remote := xray.Config{Inbounds: []xray.Inbound{{Tag: "socks", Listen: "::", Port: 1080, Protocol: "socks", Settings: json.RawMessage(`{"auth":"noauth","udp":true,"ip":"10.99.21.2"}`)}}, Outbounds: []xray.Outbound{{Tag: "direct", Protocol: "freedom"}}}
		stopRemote := startRouterXray(t, wan, remote, "1080")
		intent := &xray.RouterIntent{Version: 1, IPv6Mode: "explicit-only", Outbounds: []xray.RouterOutbound{{ID: "edge", Protocol: "socks", Address: "10.99.21.2", Port: 1080}}, Clients: []xray.RouterClient{{ID: "device", InterfaceID: "inside", Sources: []string{"10.99.20.2/32", "2001:db8:20::2/128"}, DefaultOutbound: "edge", DNSResolver: "198.18.0.53", DNSOutbound: "edge", OnFailure: "fail-closed", Rules: []xray.RouterDestinationRule{{Domains: []string{"full:blocked.example"}, Outbound: "block"}, {Domains: []string{"full:direct.example"}, Outbound: "direct"}}}}}
		config := network.Config{Version: 1, Interfaces: []network.Interface{{ID: "inside", Name: "duckos-dns-v1", Role: "lan", Kind: "physical", MTU: 1500, Management: true, DHCPClient: "none", Addresses: []string{"10.99.20.1/24", "2001:db8:20::1/64"}}, {ID: "uplink", Name: "duckos-dns-v2", Role: "wan", Kind: "physical", MTU: 1500, DHCPClient: "none", Addresses: []string{"10.99.21.1/30", "2001:db8:21::1/64"}}}, DNS: network.DNS{Upstreams: []string{"10.99.21.2"}, LeakProtection: &network.LeakProtection{Mode: network.LeakProtectionRedirect}}, Firewall: network.Firewall{Rules: []network.Rule{{ID: "internet", From: "inside", To: "uplink", Protocol: "any", Action: "accept"}}}, XrayRouting: intent}
		runtime, err := xray.RenderRouterInto(t.Context(), xray.Config{}, intent, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		stopRouter := startRouterXray(t, router, runtime, "16000")
		beforeMain := runIn(t, router, "ip", "-j", "route", "show", "table", "main")
		plan, err := network.Render(config)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("ip", "netns", "exec", router, "nft", "-f", "-")
		cmd.Stdin = strings.NewReader(plan.NFTables)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("production proxy firewall rejected: %v %s", err, out)
		}
		for _, v := range []struct{ source, dest string }{{"10.99.20.2", "198.18.0.1"}, {"2001:db8:20::2", "2001:db8:99::1"}} {
			if result, ok := routerHTTP(client, v.source, v.dest, "proxied.example"); !ok {
				t.Log("isolated firewall:", runIn(t, router, "nft", "list", "table", "inet", "duckos"))
				t.Fatalf("actual proxy traffic failed: %s -> %s: %s", v.source, v.dest, result)
			}
		}
		if _, ok := routerHTTP(client, "10.99.20.2", "198.18.0.1", "blocked.example"); ok {
			t.Fatal("domain block was bypassed")
		}
		direct, ok := routerHTTP(client, "10.99.20.2", "10.99.21.2", "direct.example")
		if !ok || !strings.Contains(direct, "10.99.21.1") {
			t.Fatal("explicit direct domain did not take direct outbound")
		}
		for _, proto := range []string{"udp", "tcp"} {
			for _, v := range []struct{ source, dest string }{{"10.99.20.2", "10.99.21.2"}, {"2001:db8:20::2", "2001:db8:21::2"}} {
				if !routerDNS(client, v.source, v.dest, proto) {
					t.Fatalf("actual proxied DNS request/reply failed: %s %s", proto, v.source)
				}
			}
		}
		if _, ok := routerHTTP(client, "2001:db8:20::10", "2001:db8:21::2", "direct.example"); ok {
			t.Fatal("unselected IPv6 bypassed explicit-only protection")
		}
		if _, ok := routerHTTP(client, "10.99.20.10", "10.99.21.2", "direct.example"); !ok {
			t.Fatal("unselected IPv4 management/direct path was disrupted")
		}
		stopRouter()
		if _, ok := routerHTTP(client, "10.99.20.2", "10.99.21.2", "proxied.example"); ok {
			t.Fatal("stopped router runtime leaked through main table")
		}
		stopRouter = startRouterXray(t, router, runtime, "16000")
		stopRemote()
		if _, ok := routerHTTP(client, "10.99.20.2", "10.99.21.2", "proxied.example"); ok {
			t.Fatal("failed upstream silently fell back to direct")
		}
		stopRouter()
		intent.Clients[0].OnFailure = "fallback-direct"
		fallback, err := xray.RenderRouterInto(t.Context(), xray.Config{}, intent, nil, map[string]bool{"edge": true})
		if err != nil {
			t.Fatal(err)
		}
		stopRouter = startRouterXray(t, router, fallback, "16000")
		if _, ok := routerHTTP(client, "10.99.20.2", "10.99.21.2", "proxied.example"); !ok {
			t.Fatal("explicit direct fallback did not work")
		}
		stopRouter()
		stopRemote = startRouterXray(t, wan, remote, "1080")
		stopRouter = startRouterXray(t, router, runtime, "16000")
		if _, ok := routerHTTP(client, "10.99.20.2", "198.18.0.1", "proxied.example"); !ok {
			t.Fatal("tunnel recovery did not restore proxy traffic")
		}

		stopRouter()
		stopRemote()
		ca, cert, key := routerTLSFixture(t)
		tlsSettings, _ := json.Marshal(map[string]any{"network": "tcp", "security": "tls", "tlsSettings": map[string]any{"certificates": []any{map[string]any{"certificate": strings.Split(strings.TrimSpace(string(cert)), "\n"), "key": strings.Split(strings.TrimSpace(string(key)), "\n")}}}})
		remoteTLS := xray.Config{Inbounds: []xray.Inbound{{Tag: "remote-vless", Listen: "::", Port: 1080, Protocol: "vless", Settings: json.RawMessage(`{"clients":[{"id":"11111111-2222-3333-4444-555555555555"}],"decryption":"none"}`), StreamSettings: tlsSettings}}, Outbounds: []xray.Outbound{{Tag: "direct", Protocol: "freedom"}}}
		startRouterXray(t, wan, remoteTLS, "1080")
		intent.Clients[0].OnFailure = "fail-closed"
		intent.Outbounds[0] = xray.RouterOutbound{ID: "edge", Protocol: "vless-tls", Address: "10.99.21.2", Port: 1080, ServerName: "edge.test", Credential: &xray.KeyRef{VaultID: "v", Revision: "r", KeyID: "credential"}, CABundle: &xray.KeyRef{VaultID: "v", Revision: "r", KeyID: "ca"}}
		secrets := func(_ context.Context, _ xray.KeyRef, purpose string) ([]byte, error) {
			if purpose == "tls-certificate" {
				return append([]byte(nil), ca...), nil
			}
			return []byte("11111111-2222-3333-4444-555555555555"), nil
		}
		tlsRuntime, err := xray.RenderRouterInto(t.Context(), xray.Config{}, intent, secrets, nil)
		if err != nil {
			t.Fatal(err)
		}
		stopTLS := startRouterXray(t, router, tlsRuntime, "16000")
		for _, v := range []struct{ source, dest string }{{"10.99.20.2", "198.18.0.1"}, {"2001:db8:20::2", "2001:db8:99::1"}} {
			if _, ok := routerHTTP(client, v.source, v.dest, "proxied.example"); !ok {
				t.Fatal("verified VLESS/TLS proxy traffic failed", v)
			}
		}
		for _, proto := range []string{"udp", "tcp"} {
			if !routerDNS(client, "10.99.20.2", "10.99.21.2", proto) {
				t.Fatal("VLESS/TLS DNS request/reply failed", proto)
			}
		}
		stopTLS()
		intent.Outbounds[0].ServerName = "wrong.example"
		wrongSNI, err := xray.RenderRouterInto(t.Context(), xray.Config{}, intent, secrets, nil)
		if err != nil {
			t.Fatal(err)
		}
		startRouterXray(t, router, wrongSNI, "16000")
		if _, ok := routerHTTP(client, "10.99.20.2", "10.99.21.2", "proxied.example"); ok {
			t.Fatal("TLS certificate name mismatch was accepted or fell back to direct")
		}
		if after := runIn(t, router, "ip", "-j", "route", "show", "table", "main"); after != beforeMain {
			t.Fatal("proxy application mutated main routing table")
		}
	})
}

// Fresh CA/leaf keys are generated inside the disposable test. No private key
// fixture is committed, logged or passed in a command argument.
func routerTLSFixture(t *testing.T) ([]byte, []byte, []byte) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "DuckOS synthetic router test CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "edge.test"}, DNSNames: []string{"edge.test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}
