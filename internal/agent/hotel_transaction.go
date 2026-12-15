package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/hotel"
	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"github.com/CrazyDuckLab/DuckOS/internal/portal"
)

// This is a crash-recovery record for the existing two documents, not a
// second room catalog. Before/Next must match the actual rooms.json exactly.
// A backup must quiesce mutations and must not omit an outstanding record.
type roomTransaction struct {
	Version      int            `json:"version"`
	Before       hotel.Model    `json:"before"`
	Next         hotel.Model    `json:"next"`
	PortalBefore *portal.Config `json:"portalBefore,omitempty"`
	PortalNext   *portal.Config `json:"portalNext,omitempty"`
}

func (h *HotelHost) writeRoomTransaction(tx roomTransaction) error {
	raw, err := json.Marshal(tx)
	if err != nil {
		return err
	}
	writer := h.writer
	if writer == nil {
		writer = writeGuestDocument
	}
	return writer(filepath.Join(h.dir, "rooms.pending.json"), raw)
}
func (h *HotelHost) clearRoomTransaction() error {
	if err := os.Remove(filepath.Join(h.dir, "rooms.pending.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := syncGuestDirectory(h.dir); err != nil {
		return persist.ErrUncertain
	}
	return nil
}
func (h *HotelHost) abortRoomTransaction(_ context.Context, tx roomTransaction, cause error) error {
	// Rollback outlives a cancelled request. It is still bounded.
	ctx, cancel := context.WithTimeout(context.Background(), PortalTimeout)
	defer cancel()
	if tx.PortalBefore != nil {
		if err := h.portal.ApplyConfiguration(ctx, *tx.PortalBefore); err != nil {
			h.degraded = errors.Join(cause, err)
			return h.degraded
		}
	}
	if err := h.clearRoomTransaction(); err != nil {
		h.degraded = errors.Join(cause, err)
		return h.degraded
	}
	return cause
}
func validateRecoveryRoomModel(m hotel.Model) error {
	// A checkout during downtime is normal, but invalid structure is not.
	copy := m
	copy.Rooms = append([]hotel.Room(nil), m.Rooms...)
	for i := range copy.Rooms {
		copy.Rooms[i].ExpiresAt = time.Time{}
	}
	return hotel.ValidateModel(copy, time.Now())
}
func (h *HotelHost) recoverRoomTransaction(ctx context.Context) error {
	path := filepath.Join(h.dir, "rooms.pending.json")
	if err := discardGuestTemporary(path); err != nil {
		return err
	}
	var tx roomTransaction
	err := readGuestDocument(path, &tx)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if tx.Version != 1 || validateRecoveryRoomModel(tx.Before) != nil || validateRecoveryRoomModel(tx.Next) != nil || (tx.PortalBefore == nil) != (tx.PortalNext == nil) {
		return errors.New("hotel: invalid recovery record")
	}
	if tx.PortalBefore != nil && (h.portal == nil || tx.PortalBefore.Validate() != nil || tx.PortalNext.Validate() != nil) {
		return errors.New("hotel: portal recovery unavailable")
	}
	var disk hotel.Model
	err = readGuestDocument(filepath.Join(h.dir, "rooms.json"), &disk)
	if errors.Is(err, os.ErrNotExist) {
		disk = hotel.Model{SchemaVersion: hotel.SchemaVersion}
	} else if err != nil {
		return err
	}
	var target *portal.Config
	switch {
	case equalRoomModels(disk, tx.Next):
		target = tx.PortalNext
	case equalRoomModels(disk, tx.Before):
		target = tx.PortalBefore
	default:
		return errors.New("hotel: recovery record does not match authoritative room table")
	}
	if target != nil {
		if err = h.portal.ApplyConfiguration(ctx, *target); err != nil {
			return err
		}
	}
	return h.clearRoomTransaction()
}
func equalRoomModels(a, b hotel.Model) bool {
	// nil/empty room lists are equivalent first-run encodings.
	if len(a.Rooms) == 0 {
		a.Rooms = nil
	}
	if len(b.Rooms) == 0 {
		b.Rooms = nil
	}
	return reflect.DeepEqual(a, b)
}
