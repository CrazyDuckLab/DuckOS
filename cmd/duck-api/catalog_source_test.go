package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/engine"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/object"
	"github.com/CrazyDuckLab/DuckOS/internal/objectlisters"
	"github.com/CrazyDuckLab/DuckOS/internal/wireguard"
	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

func TestUnifiedCatalogReadUsesAgentAuthoritativeState(t *testing.T) {
	const key = "synthetic-object-reader-assertion-key"
	ctx := t.Context()
	xc, err := xray.OpenFileCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wc, err := wireguard.OpenFileCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	access := identity.ForwardedAccess{Secret: key}
	next := http.NotFoundHandler()
	xobs := objectlisters.CatalogObserver("/xray/v1/objects/", access, next,
		objectlisters.NewXrayServerLister(xc), objectlisters.NewXrayUserLister(xc), objectlisters.NewXrayProfileLister(xc), objectlisters.NewXraySubscriptionLister(xc))
	wobs := objectlisters.CatalogObserver("/wireguard/v1/objects/", access, next,
		objectlisters.NewWireguardServerLister(wc), objectlisters.NewWireguardPeerLister(wc))
	host := agent.NewHandler(nil)
	host.EnableXray(agent.NewXrayHost(xobs, access, nil))
	host.EnableWireguard(agent.NewWireguardHost(wobs, access))
	sock := filepath.Join(shortTempDir(t), "catalog.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: host}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	e := engine.New(sock, "test")
	registerAgentCatalogListers(e, newAgentLinuxSource(sock), key)
	for _, kind := range []string{"wireguard.server", "wireguard.peer", "xray.server", "xray.user", "xray.profile", "xray.subscription"} {
		col, err := e.ObjectList(ctx, "", kind, object.CollectionParams{})
		if err != nil || !col.Complete || len(col.Items) != 0 {
			t.Fatalf("%s: %+v %v", kind, col, err)
		}
	}
	server := xray.Server{ID: "node", Name: "original", Protocol: xray.ProtocolVLESS, Transport: xray.TransportTCP, Security: xray.SecurityNone, Listen: "127.0.0.1", Port: 10443}
	if err := xc.UpsertServer(ctx, server); err != nil {
		t.Fatal(err)
	}
	if err := xc.UpsertUser(ctx, xray.User{ID: "user", ServerID: server.ID, Name: "alice", UUID: "synthetic-never-visible-secret"}); err != nil {
		t.Fatal(err)
	}
	col, err := e.ObjectList(ctx, "", "xray.user", object.CollectionParams{})
	data, _ := json.Marshal(col)
	if err != nil || !col.Complete || len(col.Items) != 1 || strings.Contains(string(data), "synthetic-never-visible-secret") {
		t.Fatalf("unsafe projection: %s %v", data, err)
	}
	first, _ := e.ObjectList(ctx, "", "xray.server", object.CollectionParams{})
	server.Name = "updated-without-api-restart"
	if err := xc.UpsertServer(ctx, server); err != nil {
		t.Fatal(err)
	}
	second, err := e.ObjectList(ctx, "", "xray.server", object.CollectionParams{})
	if err != nil || len(second.Items) != 1 || second.Items[0].DisplayName != server.Name || first.SnapshotID == second.SnapshotID {
		t.Fatalf("stale state: %+v %v", second, err)
	}
	// Host authorization must reject bad assertions; the API source reports
	// unavailable, never an authoritative empty success or a raw error body.
	bad := engine.New(sock, "test")
	registerAgentCatalogListers(bad, newAgentLinuxSource(sock), "wrong-key")
	failed, _ := bad.ObjectList(ctx, "", "xray.server", object.CollectionParams{})
	if failed.Complete || len(failed.Items) != 0 || len(failed.Issues) == 0 {
		t.Fatalf("authorization fail open: %+v", failed)
	}
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"POST", "/xray/v1/objects/xray.server", 405},
		{"GET", "/xray/v1/objects/xray.server?bad=1", 400},
		{"GET", "/xray/v1/objects/xray.server/export", 404},
		{"GET", "/xray/v1/servers", 404},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+identity.ForwardedToken(key, identity.User{Username: objectlisters.CatalogObserverPrincipal, Role: identity.ReadOnly}))
		rec := httptest.NewRecorder()
		xobs.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("%s %s = %d", tc.method, tc.path, rec.Code)
		}
	}
	if err := xc.RemoveServer(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	deleted, _ := e.ObjectList(ctx, "", "xray.server", object.CollectionParams{})
	if !deleted.Complete || len(deleted.Items) != 0 {
		t.Fatal("deleted server survived authoritative read")
	}
}
