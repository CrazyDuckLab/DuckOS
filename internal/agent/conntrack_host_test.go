package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const conntrackFixture = `ipv4 2 tcp 6 431999 ESTABLISHED src=10.0.0.5 dst=142.250.0.1 sport=51000 dport=443 src=142.250.0.1 dst=10.0.0.5 sport=443 dport=51000 mark=0 secctx=system_u:object_r:unlabeled_t:s0 zone=0 use=2
ipv4 2 udp 17 29 src=10.0.0.9 dst=10.0.0.1 sport=68 dport=67 [UNREPLIED] src=10.0.0.1 dst=10.0.0.9 sport=67 dport=68
ipv4 2 icmp 1 29 src=10.0.0.5 dst=8.8.8.8 type=8 code=0 id=42 src=8.8.8.8 dst=10.0.0.5 type=0 code=0 id=42
garbage-line-without-fields
`

func TestReadConntrackFixture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nf_conntrack")
	if err := os.WriteFile(path, []byte(conntrackFixture), 0600); err != nil {
		t.Fatal(err)
	}
	snap := ReadConntrack(path, 100)
	if !snap.Available || snap.Total != 3 || len(snap.Entries) != 3 {
		t.Fatalf("snapshot avail=%v total=%d entries=%d", snap.Available, snap.Total, len(snap.Entries))
	}
	tcp := snap.Entries[1] // deterministic order: icmp < tcp < udp
	if tcp.Protocol != "tcp" || tcp.SrcIP != "10.0.0.5" || tcp.DstPort != "443" || tcp.State != "ESTABLISHED" || tcp.Timeout != "431999" {
		t.Fatalf("tcp %+v", tcp)
	}
	if !tcp.HasReply || tcp.SrcIP != "10.0.0.5" {
		t.Fatalf("original tuple must win with reply tracked: %+v", tcp)
	}
	udp := snap.Entries[2]
	if udp.Protocol != "udp" || udp.SrcPort != "68" || udp.State != "" || !udp.HasReply {
		t.Fatalf("udp %+v", udp)
	}
	icmp := snap.Entries[0]
	if icmp.Protocol != "icmp" || icmp.SrcIP != "10.0.0.5" || icmp.DstIP != "8.8.8.8" {
		t.Fatalf("icmp %+v", icmp)
	}
}

func TestReadConntrackMissingIsHonest(t *testing.T) {
	snap := ReadConntrack(filepath.Join(t.TempDir(), "absent"), 10)
	if snap.Available || snap.Reason == "" || snap.Entries == nil {
		t.Fatalf("snapshot must be honestly unavailable: %+v", snap)
	}
}

func TestReadConntrackBounded(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 50; i++ {
		b.WriteString("ipv4 2 tcp 6 100 ESTABLISHED src=10.0.0.1 dst=10.0.0.2 sport=1000 dport=80 src=10.0.0.2 dst=10.0.0.1 sport=80 dport=1000\n")
	}
	path := filepath.Join(t.TempDir(), "nf_conntrack")
	if err := os.WriteFile(path, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	snap := ReadConntrack(path, 10)
	if snap.Total != 50 || len(snap.Entries) != 10 {
		t.Fatalf("total=%d shown=%d", snap.Total, len(snap.Entries))
	}
}

func TestConntrackIPC(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc((&Handler{}).ServeConntrack))
	defer srv.Close()
	res, err := http.Get(srv.URL + ConntrackPath)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var snap ConntrackSnapshot
	if err := json.NewDecoder(res.Body).Decode(&snap); err != nil {
		t.Fatalf("decode: %v", err)
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+ConntrackPath, nil)
	res2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != 405 {
		t.Fatalf("POST status %d", res2.StatusCode)
	}
}
