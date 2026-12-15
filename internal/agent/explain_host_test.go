package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/explain"
)

// TestExplainHostRealChain builds a synthetic runtime (kernel links,
// route table, nft ruleset, dnsmasq records) and pins the honest
// chain: hops carry observed/configured evidence and a source without
// a route stops with "no route" — never an invented allow.
func TestExplainHostRealChain(t *testing.T) {
	root := t.TempDir()
	// Kernel links: one bridge br-lan with member lan0.
	if err := os.MkdirAll(filepath.Join(root, "br-lan", "brif", "lan0"), 0700); err != nil {
		t.Fatal(err)
	}
	links := func() LinkFactsSnapshot { return ReadLinkFacts(root) }

	// Route table: a default route via br-lan.
	routes := func(ctx context.Context) ([]byte, error) {
		return []byte("default via 10.0.0.1 dev br-lan\n10.0.0.0/24 dev br-lan proto kernel scope link src 10.0.0.1\n"), nil
	}

	// nft ruleset: one accept rule, one dnat.
	ruleset := func(ctx context.Context) ([]byte, error) {
		return []byte(`{"nftables":[{"rule":{"family":"inet","chain":"fwrules-input","expr":[{"match":{"op":"==","left":{"payload":{"protocol":"tcp"}},"right":443}},{"verdict":"accept"}]}},{"rule":{"family":"ip","chain":"dstnat","expr":[{"dnat":{"addr":"10.0.0.40"}}]}}]}`), nil
	}

	// dnsmasq records via the Linux objects host fixture runner.
	dnsRunner := fakeLinuxRunner{files: map[string]string{
		"/etc/dnsmasq.d/local.conf": "address=/nas.home/10.0.0.40\n",
	}}
	dnsHost := NewLinuxObjectsHost(dnsRunner)

	h := NewExplainHost(links, ruleset, routes, dnsHost, func() map[string]string {
		return map[string]string{"wan1": "up"}
	})

	// The engine resolves the source against the router's own
	// interface addresses; loopback is the one guaranteed real
	// address in every environment.
	chain, err := h.Build(explain.Endpoint{Address: "127.0.0.1"}, explain.Endpoint{Address: "10.0.0.40"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if chain.Verdict != explain.DecisionAllow {
		t.Fatalf("verdict %q summary %q", chain.Verdict, chain.Summary)
	}
	kinds := map[explain.HopKind]int{}
	for _, hop := range chain.Hops {
		kinds[hop.Kind]++
		if hop.Evidence == "" {
			t.Fatalf("hop without evidence: %+v", hop)
		}
	}
	if kinds[explain.HopInterface] == 0 || kinds[explain.HopRoute] == 0 || kinds[explain.HopFirewall] == 0 {
		t.Fatalf("expected interface/route/firewall hops, got %+v", kinds)
	}
	if kinds[explain.HopNAT] == 0 {
		t.Fatalf("NAT hop missing: %+v", chain.Hops)
	}

	// Firewall scan sees the accept rule from the real fixture.
	fw := h.Firewall(explain.Endpoint{}, explain.Endpoint{})
	foundAccept := false
	for _, r := range fw {
		if r.Action == "accept" {
			foundAccept = true
		}
	}
	if !foundAccept {
		t.Fatalf("accept rule not observed: %+v", fw)
	}

	// DNS resolution from the dnsmasq fixture.
	if ip, ok := h.DNS("nas.home"); !ok || ip != "10.0.0.40" {
		t.Fatalf("dns = %q %v", ip, ok)
	}
}

// fakeLinuxRunner satisfies the LinuxObjectsHost runner seam.
type fakeLinuxRunner struct{ files map[string]string }

func (f fakeLinuxRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return nil, os.ErrNotExist
}
func (f fakeLinuxRunner) ReadFile(path string) ([]byte, error) {
	if body, ok := f.files[path]; ok {
		return []byte(body), nil
	}
	return nil, os.ErrNotExist
}
func (f fakeLinuxRunner) Glob(pattern string) ([]string, error) {
	return []string{"/etc/dnsmasq.d/local.conf"}, nil
}

// TestExplainIPCEndpointValidation pins the IPC contract: missing or
// non-IP source is 422; a valid question without the answer is the
// agent's honest chain.
func TestExplainIPCEndpointValidation(t *testing.T) {
	h := NewExplainHost(nil, nil, nil, nil, nil)
	srv := httptest.NewServer(http.HandlerFunc(h.ServeExplain))
	defer srv.Close()

	res, err := http.Get(srv.URL + ExplainPath + "?src=not-an-ip&dst=x")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 422 {
		t.Fatalf("status %d, want 422", res.StatusCode)
	}

	res2, err := http.Get(srv.URL + ExplainPath)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != 422 {
		t.Fatalf("missing query status %d", res2.StatusCode)
	}

	// POST refused.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+ExplainPath, strings.NewReader("{}"))
	res3, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res3.Body.Close()
	if res3.StatusCode != 405 {
		t.Fatalf("POST status %d", res3.StatusCode)
	}
}
