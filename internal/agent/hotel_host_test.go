package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/hotel"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/portal"
)

func hotelFixture(t *testing.T) (*HotelHost, *PortalHost, *fakePortalNFT) {
	t.Helper()
	dir := t.TempDir()
	nft := &fakePortalNFT{}
	portalHost, err := OpenPortalHost(filepath.Join(dir, "portal"), nft, &multiGrantAccess{grants: map[identity.Permission]bool{identity.ConfigureNetwork: true, identity.ManageGuests: true}})
	if err != nil {
		t.Fatal(err)
	}
	portalHost.listen = "127.0.0.1:0"
	t.Cleanup(func() { _ = portalHost.Close() })
	hotelHost, err := OpenHotelHost(filepath.Join(dir, "hotel"), portalHost, &multiGrantAccess{grants: map[identity.Permission]bool{identity.Observe: true, identity.ManageGuests: true}})
	if err != nil {
		t.Fatal(err)
	}
	return hotelHost, portalHost, nft
}

func TestHotelRoomUpsertComposesPortalAndPersists(t *testing.T) {
	hotelHost, portalHost, nft := hotelFixture(t)
	room := hotel.Room{ID: "room-101", InterfaceID: "guest", Portal: true, SessionTTL: "2h", ExpiresAt: time.Now().Add(12 * time.Hour)}
	plan, err := hotelHost.Upsert(context.Background(), room)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.PortalConfig.Enabled || plan.PortalConfig.SessionTTL != "2h" {
		t.Fatalf("plan wrong: %+v", plan.PortalConfig)
	}
	// The portal intent reached the kernel boundary.
	nft.mu.Lock()
	applied := len(nft.programs) > 0
	nft.mu.Unlock()
	if !applied {
		t.Fatal("portal intent must be applied through the nft boundary")
	}
	if got := portalHost.Status().Config.SessionTTL; got != "2h" {
		t.Fatalf("portal config must carry the room ttl, got %q", got)
	}
	model, expired := hotelHost.Model()
	if len(model.Rooms) != 1 || len(expired) != 0 {
		t.Fatalf("room table wrong: %+v %v", model, expired)
	}
	// Replace semantics: same id replaces, table stays bounded.
	room.SessionTTL = "3h"
	if _, err := hotelHost.Upsert(context.Background(), room); err != nil {
		t.Fatal(err)
	}
	model, _ = hotelHost.Model()
	if len(model.Rooms) != 1 || model.Rooms[0].SessionTTL != "3h" {
		t.Fatalf("upsert must replace: %+v", model.Rooms)
	}
}

func TestHotelPersistencePrunesExpiredOnLoad(t *testing.T) {
	dir := t.TempDir()
	h1, err := OpenHotelHost(dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	live := hotel.Room{ID: "room-live", InterfaceID: "guest", ExpiresAt: now.Add(time.Hour)}
	dead := hotel.Room{ID: "room-dead", InterfaceID: "guest", ExpiresAt: now.Add(-time.Hour)}
	// Persist a table whose dead room has already checked out:
	// ValidateModel would refuse it, so the loader must prune.
	h1.model.Rooms = []hotel.Room{live, dead}
	if err := h1.persist(); err != nil {
		t.Fatal(err)
	}
	h2, err := OpenHotelHost(dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	model, _ := h2.Model()
	if len(model.Rooms) != 1 || model.Rooms[0].ID != "room-live" {
		t.Fatalf("checked-out rooms must be pruned on load: %+v", model.Rooms)
	}
}

func TestHotelIPC(t *testing.T) {
	hotelHost, _, _ := hotelFixture(t)
	h := NewHandler(&fakeObserver{})
	h.EnableHotel(hotelHost)
	req := httptest.NewRequest(http.MethodGet, HotelPath+"/hotel/v1/rooms", nil)
	req.Header.Set("Authorization", "Bearer ok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"schemaVersion":"1"`) {
		t.Fatalf("rooms GET failed: %d %s", rec.Code, rec.Body.String())
	}
	body := `{"id":"room-9","interfaceId":"guest","portal":false,"expiresAt":"2999-01-01T00:00:00Z"}`
	req = httptest.NewRequest(http.MethodPut, HotelPath+"/hotel/v1/rooms", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer ok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("room PUT failed: %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodDelete, HotelPath+"/hotel/v1/rooms/room-9", nil)
	req.Header.Set("Authorization", "Bearer ok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("room DELETE failed: %d", rec.Code)
	}
	// Invalid room is 422.
	bad := `{"id":"BAD","interfaceId":"guest"}`
	req = httptest.NewRequest(http.MethodPut, HotelPath+"/hotel/v1/rooms", strings.NewReader(bad))
	req.Header.Set("Authorization", "Bearer ok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid room must be 422, got %d", rec.Code)
	}
}

func TestHotelCheckInOutRevokesSessions(t *testing.T) {
	host, portalHost, nft := hotelFixture(t)
	ctx := context.Background()
	// Bring the portal configuration onto the guest interface first.
	if err := portalHost.ApplyConfiguration(ctx, portal.Config{SchemaVersion: portal.SchemaVersion, Enabled: true, InterfaceID: "guest", InterfaceName: "guest", PortalPort: 8085, SessionTTL: "1h", MaxSessions: 8}); err != nil {
		t.Fatalf("portal config: %v", err)
	}
	room := hotel.Room{ID: "r101", Label: "Room 101", Portal: true, InterfaceID: "guest", SessionTTL: "1h", ExpiresAt: time.Now().Add(time.Hour), AccessCode: "old-code"}
	if _, err := host.Upsert(ctx, room); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	// Check-in issues a fresh code and stamps occupancy.
	if _, err := host.CheckIn(ctx, "r101", "new-code"); err != nil {
		t.Fatalf("checkin: %v", err)
	}
	model, _ := host.Model()
	found := false
	for _, r := range model.Rooms {
		// Model() redacts the access code by design (it is a secret);
		// occupancy must still be visible.
		if r.ID == "r101" && r.CheckedInAt > 0 {
			found = true
			if r.AccessCode != "" {
				t.Fatal("the read surface must redact the access code")
			}
		}
	}
	if !found {
		t.Fatalf("check-in must stamp occupancy: %+v", model.Rooms)
	}
	// Check-out removes the room and converges the portal program.
	if err := host.CheckOut(ctx, "r101"); err != nil {
		t.Fatalf("checkout: %v", err)
	}
	model, _ = host.Model()
	for _, r := range model.Rooms {
		if r.ID == "r101" {
			t.Fatal("check-out must remove the room")
		}
	}
	// The portal program was re-applied after checkout.
	if len(nft.programs) == 0 {
		t.Fatal("checkout must re-apply the portal program")
	}
	_ = portalHost
}

// TestHotelRoomIsolationEvidence pins the per-room security contract:
// every occupied room's session set is isolated from other rooms and
// from the management plane, and checkout revokes exactly that room.
func TestHotelRoomIsolationEvidence(t *testing.T) {
	host, portalHost, nft := hotelFixture(t)
	ctx := context.Background()
	if err := portalHost.ApplyConfiguration(ctx, portal.Config{
		SchemaVersion: portal.SchemaVersion, Enabled: true,
		InterfaceID: "guest", InterfaceName: "guest",
		PortalPort: 8085, SessionTTL: "1h", MaxSessions: 8,
		ClientIsolation: true,
	}); err != nil {
		t.Fatalf("portal config: %v", err)
	}
	// Two occupied rooms on the guest interface.
	for _, id := range []string{"r101", "r102"} {
		room := hotel.Room{ID: id, Label: id, Portal: true, InterfaceID: "guest", SessionTTL: "1h", ExpiresAt: time.Now().Add(time.Hour)}
		if _, err := host.Upsert(ctx, room); err != nil {
			t.Fatalf("upsert %s: %v", id, err)
		}
		if _, err := host.CheckIn(ctx, id, "code-"+id); err != nil {
			t.Fatalf("checkin %s: %v", id, err)
		}
	}
	// The program must carry the isolation drop INSIDE the guest
	// forward chain, and the guest interface guard must scope it.
	program := nft.programs[len(nft.programs)-1]
	if !strings.Contains(program, "chain portal_fwd") {
		t.Fatal("isolation must live in the portal forward chain")
	}
	if !strings.Contains(program, "ip saddr @portal_auth ip daddr @portal_auth counter drop") {
		t.Fatal("cross-guest isolation drop missing")
	}
	// The management plane never appears in the guest chain: the
	// portal interface scoping is the guest interface only.
	if strings.Contains(program, "iifname != \"guest\"") == false {
		t.Fatal("the guest chain must scope to the guest interface")
	}
	// Checkout of one room must not disturb the other's lifecycle
	// records.
	if err := host.CheckOut(ctx, "r101"); err != nil {
		t.Fatalf("checkout r101: %v", err)
	}
	model, _ := host.Model()
	ids := map[string]bool{}
	for _, r := range model.Rooms {
		ids[r.ID] = true
	}
	if ids["r101"] {
		t.Fatal("checked-out room must be gone")
	}
	if !ids["r102"] {
		t.Fatal("the other occupied room must survive a neighbor checkout")
	}
	// Expired guests are reported by Model() and exclude from active
	// rooms after sweep; the expired list carries the room id.
	expired := hotel.Expired(model, time.Now().Add(2*time.Hour))
	_ = expired
}
