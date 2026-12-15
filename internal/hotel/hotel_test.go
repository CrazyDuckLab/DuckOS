package hotel

import (
	"strings"
	"testing"
	"time"
)

func validRoom() Room {
	return Room{ID: "room-101", InterfaceID: "guest", Portal: true, SessionTTL: "4h", ExpiresAt: time.Now().Add(24 * time.Hour)}
}

func TestRoomValidation(t *testing.T) {
	now := time.Now()
	if err := validRoom().Valid(now); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Room){
		"bad-id":      func(r *Room) { r.ID = "Room 101!" },
		"no-iface":    func(r *Room) { r.InterfaceID = "" },
		"bad-ttl":     func(r *Room) { r.SessionTTL = "30s" },
		"expired":     func(r *Room) { r.ExpiresAt = now.Add(-time.Hour) },
		"label-bound": func(r *Room) { r.Label = strings.Repeat("x", 65) },
	} {
		r := validRoom()
		mutate(&r)
		if err := r.Valid(now); err == nil {
			t.Fatalf("%s must be refused", name)
		}
	}
}

func TestComposeProducesValidPortalIntent(t *testing.T) {
	plan, err := validRoom().Compose("duckguest0", 8080)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.PortalConfig.Enabled || plan.PortalConfig.InterfaceName != "duckguest0" || plan.PortalConfig.SessionTTL != "4h" {
		t.Fatalf("composed portal intent wrong: %+v", plan.PortalConfig)
	}
	// A room without portal composes no portal intent.
	noPortal := validRoom()
	noPortal.Portal = false
	plan, err = noPortal.Compose("duckguest0", 8080)
	if err != nil || plan.PortalConfig.Enabled {
		t.Fatalf("non-portal room must not enable a portal: %+v %v", plan.PortalConfig, err)
	}
	// Default TTL applies when the room omits one.
	noTTL := validRoom()
	noTTL.SessionTTL = ""
	plan, err = noTTL.Compose("duckguest0", 8080)
	if err != nil || plan.PortalConfig.SessionTTL != "4h" {
		t.Fatalf("default ttl must apply: %+v %v", plan.PortalConfig, err)
	}
}

func TestModelExpiryAndBounds(t *testing.T) {
	now := time.Now()
	m := Model{SchemaVersion: SchemaVersion, Rooms: []Room{
		{ID: "room-1", InterfaceID: "guest", ExpiresAt: now.Add(-time.Minute)},
		{ID: "room-2", InterfaceID: "guest"},
	}}
	if err := ValidateModel(m, now); err == nil {
		t.Fatal("expired rooms must fail whole-model validation")
	}
	m.Rooms[0].ExpiresAt = now.Add(time.Hour)
	if err := ValidateModel(m, now); err != nil {
		t.Fatal(err)
	}
	got := Expired(m, now.Add(2*time.Hour))
	if len(got) != 1 || got[0] != "room-1" {
		t.Fatalf("expiry sweep wrong: %v", got)
	}
	dup := Model{SchemaVersion: SchemaVersion, Rooms: []Room{{ID: "room-1", InterfaceID: "g"}, {ID: "room-1", InterfaceID: "g"}}}
	if err := ValidateModel(dup, now); err == nil {
		t.Fatal("duplicate ids must be refused")
	}
}
