package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/hotel"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/persist"
)

// HotelPath is the Agent IPC route for the Hotel Mode room table.
const HotelPath = "/agent/v1/hotel"

// HotelTimeout bounds one hotel IPC call.
const HotelTimeout = 8 * time.Second

// HotelHost owns the persisted room table. Rooms are a preset layer:
// applying a room composes the underlying intents (portal, QoS class)
// through their own existing surfaces; the host never implements
// firewall, DHCP or shaping itself.
type HotelHost struct {
	mu       sync.Mutex
	writer   func(string, []byte) error
	degraded error
	dir      string
	model    hotel.Model
	portal   *PortalHost
	Access   UPnPAccess
}

func OpenHotelHost(dir string, portal *PortalHost, acc UPnPAccess) (*HotelHost, error) {
	if dir == "" {
		return nil, errors.New("hotel: directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	h := &HotelHost{dir: dir, portal: portal, Access: acc}
	path := filepath.Join(dir, "rooms.json")
	if err := discardGuestTemporary(path); err != nil {
		return nil, err
	}
	var loaded hotel.Model
	err := readGuestDocument(path, &loaded)
	if errors.Is(err, os.ErrNotExist) {
		h.model = hotel.Model{SchemaVersion: hotel.SchemaVersion}
	} else if err != nil {
		return nil, err
	} else {
		// Only expiry is prunable. Unsupported schemas, duplicate IDs and invalid
		// live records must not be converted into a successfully loaded table.
		now := time.Now()
		next := loaded
		next.Rooms = nil
		for _, room := range loaded.Rooms {
			check := room
			if !room.ExpiresAt.IsZero() && !now.Before(room.ExpiresAt) {
				check.ExpiresAt = time.Time{}
			}
			if err := check.Valid(now); err != nil {
				return nil, err
			}
		}
		checked := loaded
		checked.Rooms = append([]hotel.Room(nil), loaded.Rooms...)
		for i := range checked.Rooms {
			checked.Rooms[i].ExpiresAt = time.Time{}
		}
		if err := hotel.ValidateModel(checked, now); err != nil {
			return nil, err
		}
		for _, room := range loaded.Rooms {
			if room.ExpiresAt.IsZero() || now.Before(room.ExpiresAt) {
				next.Rooms = append(next.Rooms, room)
			}
		}
		h.model = next
	}

	if err := h.recoverRoomTransaction(context.Background()); err != nil {
		return nil, err
	}
	return h, nil
}

func (h *HotelHost) persist() error {
	raw, err := json.MarshalIndent(h.model, "", "  ")
	if err != nil {
		return err
	}
	writer := h.writer
	if writer == nil {
		writer = writeGuestDocument
	}
	return writer(filepath.Join(h.dir, "rooms.json"), raw)
}

// Upsert adds or replaces a room and, when the room binds the portal,
// composes and applies the portal intent through the portal host.
func (h *HotelHost) Upsert(ctx context.Context, room hotel.Room) (hotel.Plan, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.degraded != nil {
		return hotel.Plan{}, h.degraded
	}
	previous := h.model
	next := previous
	next.Rooms = append([]hotel.Room(nil), previous.Rooms...)
	replaced := false
	for i := range next.Rooms {
		if next.Rooms[i].ID == room.ID {
			next.Rooms[i] = room
			replaced = true
			break
		}
	}
	if !replaced {
		next.Rooms = append(next.Rooms, room)
	}
	if err := hotel.ValidateModel(next, time.Now()); err != nil {
		return hotel.Plan{}, err
	}
	plan, err := h.prepareRoomPlan(room)
	if err != nil {
		return hotel.Plan{}, err
	}
	tx := roomTransaction{Version: 1, Before: previous, Next: next}
	if room.Portal {
		before := h.portal.Status().Config
		after := plan.PortalConfig
		tx.PortalBefore = &before
		tx.PortalNext = &after
	}
	if err = h.writeRoomTransaction(tx); err != nil {
		if errors.Is(err, persist.ErrUncertain) {
			h.degraded = err
		}
		return hotel.Plan{}, err
	}
	if tx.PortalNext != nil {
		if err = h.portal.ApplyConfiguration(ctx, *tx.PortalNext); err != nil {
			return hotel.Plan{}, h.abortRoomTransaction(ctx, tx, err)
		}
	}
	h.model = next
	if err = h.persist(); err != nil {
		if errors.Is(err, persist.ErrUncertain) {
			h.degraded = err
			return hotel.Plan{}, err
		}
		h.model = previous
		return hotel.Plan{}, h.abortRoomTransaction(ctx, tx, err)
	}
	if err = h.clearRoomTransaction(); err != nil {
		h.degraded = err
		return hotel.Plan{}, err
	}

	return plan, nil
}

// prepareRoomPlan validates composition without modifying the portal.
// AccessCode is lifecycle metadata (issued/retired with check-in/out)
// and is allowed; enforcement itself stays on the portal session
// path. Bandwidth classes remain honestly unavailable until the QoS
// per-class plumbing is qualified.
func (h *HotelHost) prepareRoomPlan(room hotel.Room) (hotel.Plan, error) {
	if room.BandwidthClass != "" {
		return hotel.Plan{}, errors.New("hotel: bandwidth classes are unavailable until QoS per-class shaping is qualified")
	}
	// Isolation inheritance: a room that does not make an explicit
	// choice keeps the live portal policy, so a hotel-wide isolation
	// decision can never be silently downgraded by a per-room edit.
	if room.Portal && !room.IsolationExplicit {
		if status := h.portal.Status(); status.ConfigurationAvailable {
			room.ClientIsolation = status.Config.ClientIsolation
		}
	}
	if !room.Portal {
		return room.Compose("", 0)
	}
	if h.portal == nil {
		return hotel.Plan{}, errors.New("hotel: portal service is required")
	}
	status := h.portal.Status()
	if !status.ConfigurationAvailable {
		return hotel.Plan{}, ErrPortalSafeApplyUnavailable
	}
	cfg := status.Config
	if cfg.InterfaceID != room.InterfaceID {
		return hotel.Plan{}, errors.New("hotel: room must reference the configured guest interface")
	}
	return room.Compose(cfg.InterfaceName, cfg.PortalPort)
}

// Remove deletes a room.
func (h *HotelHost) Remove(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.degraded != nil {
		return h.degraded
	}
	previous := h.model
	kept := make([]hotel.Room, 0, len(h.model.Rooms))
	found := false
	for _, r := range h.model.Rooms {
		if r.ID == id {
			found = true
			continue
		}
		kept = append(kept, r)
	}
	if !found {
		return errors.New("hotel: unknown room")
	}
	h.model.Rooms = kept
	err := h.persist()
	if err != nil {
		if errors.Is(err, persist.ErrUncertain) {
			h.degraded = err
		} else {
			h.model = previous
		}
	}
	return err
}

// Model returns a copy of the room table plus the expired ids.
func (h *HotelHost) Model() (hotel.Model, []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := hotel.Model{SchemaVersion: h.model.SchemaVersion, Rooms: append([]hotel.Room(nil), h.model.Rooms...)}
	for i := range out.Rooms {
		out.Rooms[i].AccessCode = ""
	}
	return out, hotel.Expired(h.model, time.Now())
}

// ServeHTTP is the Agent IPC dispatcher for /agent/v1/hotel:
//
//	GET    /hotel/v1/rooms        -> model + expired
//	PUT    /hotel/v1/rooms        -> upsert room (body: room)
//	DELETE /hotel/v1/rooms/{id}   -> remove room
func (h *HotelHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if h.Access == nil {
		problem(w, 503, "hotel_unauthorized_surface")
		return
	}
	tail := strings.TrimPrefix(r.URL.EscapedPath(), HotelPath)
	tail = strings.Trim(tail, "/")
	if strings.HasPrefix(tail, "hotel/v1/") {
		tail = strings.TrimPrefix(tail, "hotel/v1/")
	}
	ctx, cancel := context.WithTimeout(r.Context(), HotelTimeout)
	defer cancel()
	switch {
	case r.Method == http.MethodGet && (tail == "rooms" || tail == ""):
		if !h.authorize(w, r, false) {
			return
		}
		model, expired := h.Model()
		writeJSONAgent(w, 200, map[string]any{"model": model, "expired": expired})
	case r.Method == http.MethodPut && tail == "rooms":
		if !h.authorize(w, r, true) {
			return
		}
		var room hotel.Room
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&room); err != nil {
			problem(w, 400, "invalid_request")
			return
		}
		plan, err := h.Upsert(ctx, room)
		if err != nil {
			problem(w, 422, "room_refused")
			return
		}
		writeJSONAgent(w, 200, plan)
	case r.Method == http.MethodPost && strings.HasPrefix(tail, "rooms/") && strings.HasSuffix(tail, "/checkin"):
		if !h.authorize(w, r, true) {
			return
		}
		id := strings.TrimSuffix(strings.TrimPrefix(tail, "rooms/"), "/checkin")
		var body struct {
			AccessCode string `json:"accessCode"`
		}
		if r.ContentLength > 0 {
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
				problem(w, 400, "invalid_request")
				return
			}
		}
		plan, err := h.CheckIn(ctx, id, body.AccessCode)
		if err != nil {
			problem(w, 422, "checkin_refused")
			return
		}
		writeJSONAgent(w, 200, plan)
	case r.Method == http.MethodPost && strings.HasPrefix(tail, "rooms/") && strings.HasSuffix(tail, "/checkout"):
		if !h.authorize(w, r, true) {
			return
		}
		id := strings.TrimSuffix(strings.TrimPrefix(tail, "rooms/"), "/checkout")
		if err := h.CheckOut(ctx, id); err != nil {
			problem(w, 422, "checkout_refused")
			return
		}
		writeJSONAgent(w, 200, map[string]any{"status": "ok"})
	case r.Method == http.MethodDelete && strings.HasPrefix(tail, "rooms/"):
		if !h.authorize(w, r, true) {
			return
		}
		id := strings.TrimPrefix(tail, "rooms/")
		if err := h.Remove(id); err != nil {
			problem(w, 404, "unknown_room")
			return
		}
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
	default:
		problem(w, 404, "unknown_operation")
	}
}

func (h *HotelHost) authorize(w http.ResponseWriter, r *http.Request, mutation bool) bool {
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	perm := identity.Observe
	if mutation {
		perm = identity.ManageGuests
	}
	if _, err := h.Access.Authorize(v[7:], perm); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}

// CheckIn marks a room occupied: the room must already exist as a
// configured plan (Upsert) and gains an access-code lifecycle record.
// The portal session revocation happens through the session sweep —
// a fresh check-in starts with zero authorized sessions because the
// room's plan was applied with an empty authorized set.
func (h *HotelHost) CheckIn(ctx context.Context, id, accessCode string) (hotel.Plan, error) {
	h.mu.Lock()
	var target *hotel.Room
	for i := range h.model.Rooms {
		if h.model.Rooms[i].ID == id {
			target = &h.model.Rooms[i]
			break
		}
	}
	if target == nil {
		h.mu.Unlock()
		return hotel.Plan{}, errors.New("hotel: room is not configured")
	}
	room := *target
	room.AccessCode = accessCode
	room.CheckedInAt = time.Now().Unix()
	h.mu.Unlock()
	return h.Upsert(ctx, room)
}

// CheckOut revokes the room: the plan is removed (portal program
// converges without the room's authorized set) and the access code
// is retired by dropping the record. Session revocation is the
// program re-apply: the room's authorized entries disappear from the
// nft set within the sweep deadline.
func (h *HotelHost) CheckOut(ctx context.Context, id string) error {
	h.mu.Lock()
	h.model.Rooms = append([]hotel.Room(nil), h.model.Rooms...)
	found := false
	for _, r := range h.model.Rooms {
		if r.ID == id {
			found = true
			break
		}
	}
	h.mu.Unlock()
	if !found {
		return errors.New("hotel: room is not configured")
	}
	if err := h.Remove(id); err != nil {
		return err
	}
	// Converge the portal program immediately so the removed room's
	// sessions stop forwarding on this verb, not on the next sweep.
	return h.portal.Reconcile(ctx)
}
