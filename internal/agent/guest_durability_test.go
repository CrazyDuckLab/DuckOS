package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/CrazyDuckLab/DuckOS/internal/persist"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/hotel"
	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/portal"
)

func TestPortalRestartPreservesExactSessionDeadline(t *testing.T) {
	h := portalHost(t, &fakePortalNFT{})
	now := time.Now().UTC()
	original := portal.Session{IP: "198.51.100.42", AuthorizedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(2 * time.Hour)}
	raw, _ := json.Marshal(portal.Store{SchemaVersion: portal.SchemaVersion, Sessions: []portal.Session{original}})
	if err := os.WriteFile(filepath.Join(h.dir, "sessions.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenPortalHost(h.dir, &fakePortalNFT{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := reopened.Status().Sessions
	if len(rows) != 1 || !rows[0].ExpiresAt.Equal(original.ExpiresAt) {
		t.Fatalf("restart changed absolute expiry: %+v", rows)
	}
}
func TestPortalSessionWriteFailureDoesNotAuthorize(t *testing.T) {
	nft := &fakePortalNFT{}
	h := activePortalHost(t, nft)
	if err := os.Mkdir(filepath.Join(h.dir, "sessions.json.tmp"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AuthorizeSession(context.Background(), "198.51.100.42", ""); err == nil {
		t.Fatal("session persistence failure reported success")
	}
	if h.sessions.IsAuthorized("198.51.100.42", time.Now()) {
		t.Fatal("failed persistence published authorization")
	}
	if nft.calls != 1 {
		t.Fatal("uncommitted session reached kernel")
	}
}
func TestHotelFailedWriteDoesNotPublishModel(t *testing.T) {
	for _, remove := range []bool{false, true} {
		t.Run(map[bool]string{false: "upsert", true: "remove"}[remove], func(t *testing.T) {
			h, err := OpenHotelHost(t.TempDir(), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			room := hotel.Room{ID: "room-one", InterfaceID: "guest"}
			if _, err = h.Upsert(context.Background(), room); err != nil {
				t.Fatal(err)
			}
			before, _ := h.Model()
			if err = os.Mkdir(filepath.Join(h.dir, "rooms.json.tmp"), 0700); err != nil {
				t.Fatal(err)
			}
			if remove {
				err = h.Remove(room.ID)
			} else {
				room.Label = "changed"
				_, err = h.Upsert(context.Background(), room)
			}
			if err == nil {
				t.Fatal("persistence failure reported success")
			}
			after, _ := h.Model()
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("failed write published model: %+v", after)
			}
		})
	}
}
func TestGuestStoresRefuseInvalidDocuments(t *testing.T) {
	for _, raw := range []string{`null`, `{"schemaVersion":"99","rooms":[]}`, `{"schemaVersion":"1","rooms":[{"id":"BAD","interfaceId":"guest"}]}`, `{"schemaVersion":"1","rooms":[],"unknown":true}`} {
		t.Run(raw, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "rooms.json"), []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := OpenHotelHost(dir, nil, nil); err == nil {
				t.Fatal("invalid room document accepted")
			}
		})
	}
	t.Run("portal session read error", func(t *testing.T) {
		h := portalHost(t, &fakePortalNFT{})
		if err := os.Mkdir(filepath.Join(h.dir, "sessions.json"), 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenPortalHost(h.dir, &fakePortalNFT{}, nil); err == nil {
			t.Fatal("unreadable session document ignored")
		}
	})
}

func TestGuestDocumentCommitBoundaries(t *testing.T) {
	for _, stage := range []string{"write", "file-sync", "close", "rename", "directory-sync"} {
		t.Run(stage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			before := []byte(`{"version":1}`)
			next := []byte(`{"version":2}`)
			if err := writeGuestDocument(path, before); err != nil {
				t.Fatal(err)
			}
			err := writeGuestDocumentAt(path, next, func(at string) error {
				if at == stage {
					return errors.New("injected failure")
				}
				return nil
			})
			if err == nil {
				t.Fatal("failure reported success")
			}
			got, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			expected := before
			if stage == "directory-sync" {
				expected = next
				if !errors.Is(err, persist.ErrUncertain) {
					t.Fatal("post-rename outcome not classified")
				}
			} else if errors.Is(err, persist.ErrUncertain) {
				t.Fatal("pre-rename marked uncertain")
			}
			if !bytes.Equal(bytes.TrimSpace(got), expected) {
				t.Fatalf("unexpected committed bytes: %s", got)
			}
			info, _ := os.Stat(path)
			if info.Mode().Perm() != 0600 {
				t.Fatal("state file not private")
			}
		})
	}
}
func TestPortalUncertainGrantStaysRestrictedUntilExactReconcile(t *testing.T) {
	nft := &fakePortalNFT{}
	h := activePortalHost(t, nft)
	h.writer = func(path string, raw []byte) error {
		return writeGuestDocumentAt(path, raw, func(stage string) error {
			if stage == "directory-sync" {
				return errors.New("fsync uncertainty")
			}
			return nil
		})
	}
	if _, err := h.AuthorizeSession(context.Background(), "198.51.100.42", ""); !errors.Is(err, persist.ErrUncertain) {
		t.Fatal(err)
	}
	if len(h.Status().AuthorizedIP) != 0 || h.Status().LastError == "" {
		t.Fatal("uncertain grant published as authorized")
	}
	if _, err := h.AuthorizeSession(context.Background(), "198.51.100.43", ""); err == nil {
		t.Fatal("degraded store admitted more mutations")
	}
	h.writer = nil
	if err := h.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.Status().Sessions) != 1 {
		t.Fatal("exact durable state not reconciled")
	}
}
func TestPortalFailedRenewalRestoresOriginalSession(t *testing.T) {
	nft := &fakePortalNFT{}
	h := activePortalHost(t, nft)
	original, err := h.AuthorizeSession(context.Background(), "198.51.100.42", "")
	if err != nil {
		t.Fatal(err)
	}
	nft.failAt = nft.calls + 1
	if _, err = h.AuthorizeSession(context.Background(), original.IP, ""); err == nil {
		t.Fatal("failed kernel renewal reported success")
	}
	rows := h.Status().Sessions
	if len(rows) != 1 || !rows[0].ExpiresAt.Equal(original.ExpiresAt) {
		t.Fatal("failed renewal lost original session")
	}
}
func TestHotelUncertainMutationRefusesFurtherWrites(t *testing.T) {
	h, err := OpenHotelHost(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.writer = func(path string, raw []byte) error {
		return writeGuestDocumentAt(path, raw, func(stage string) error {
			if filepath.Base(path) == "rooms.json" && stage == "directory-sync" {
				return errors.New("injected uncertainty")
			}
			return nil
		})
	}
	room := hotel.Room{ID: "room-one", InterfaceID: "guest"}
	if _, err = h.Upsert(context.Background(), room); !errors.Is(err, persist.ErrUncertain) {
		t.Fatal(err)
	}
	model, _ := h.Model()
	if len(model.Rooms) != 1 {
		t.Fatal("uncertain published state rolled back in memory")
	}
	if err = h.Remove(room.ID); err == nil {
		t.Fatal("uncertain store admitted another write")
	}
}

func TestHotelRestartReconcilesInterruptedPortalComposition(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-room-commit", true: "after-room-commit"}[committed], func(t *testing.T) {
			h, p, _ := hotelFixture(t)
			before, _ := h.Model()
			portalBefore := p.Status().Config
			room := hotel.Room{ID: "room-recover", InterfaceID: "guest", Portal: true, SessionTTL: "2h"}
			plan, err := h.prepareRoomPlan(room)
			if err != nil {
				t.Fatal(err)
			}
			next := hotel.Model{SchemaVersion: hotel.SchemaVersion, Rooms: []hotel.Room{room}}
			tx := roomTransaction{Version: 1, Before: before, Next: next, PortalBefore: &portalBefore, PortalNext: &plan.PortalConfig}
			if err = h.writeRoomTransaction(tx); err != nil {
				t.Fatal(err)
			}
			// Simulate a crash after successful portal configuration and before/after
			// the independent room document's durable rename.
			if err = p.Configure(context.Background(), plan.PortalConfig); err != nil {
				t.Fatal(err)
			}
			if committed {
				h.model = next
				if err = h.persist(); err != nil {
					t.Fatal(err)
				}
			}
			reopened, err := OpenHotelHost(h.dir, p, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := reopened.Model()
			if committed {
				if len(got.Rooms) != 1 || !p.Status().Config.Enabled {
					t.Fatal("committed pair not recovered")
				}
			} else {
				if len(got.Rooms) != 0 || p.Status().Config.Enabled {
					t.Fatal("uncommitted portal composition survived")
				}
			}
			if _, err = os.Stat(filepath.Join(h.dir, "rooms.pending.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("completed recovery record retained", err)
			}
		})
	}
}
func TestHotelRefusesUnimplementedRoomEnforcement(t *testing.T) {
	h, p, nft := hotelFixture(t)
	before := p.Status().Config
	for _, room := range []hotel.Room{{ID: "room-b", InterfaceID: "guest", Portal: true, BandwidthClass: "class-a"}, {ID: "room-c", InterfaceID: "other-lan", Portal: true}} {
		if _, err := h.Upsert(context.Background(), room); err == nil {
			t.Fatal("unimplemented enforcement accepted")
		}
	}
	if nft.calls != 0 || !reflect.DeepEqual(p.Status().Config, before) {
		t.Fatal("refused room changed portal")
	}
}

func TestProductionPortalConfigurationRequiresCanonicalSafeApply(t *testing.T) {
	h := portalHost(t, &fakePortalNFT{})
	h.RequireSafeApplyConfiguration()
	before := h.Status().Config
	if h.Status().ConfigurationAvailable {
		t.Fatal("production mutation gate advertised available")
	}
	if err := h.Configure(context.Background(), before); !errors.Is(err, ErrPortalSafeApplyUnavailable) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, h.Status().Config) {
		t.Fatal("gated operation changed state")
	}
}
func TestGuestGuardRefusesManagementOrUnownedInterfaces(t *testing.T) {
	guest := portal.Config{Enabled: true, InterfaceID: "guest", InterfaceName: "brguest"}
	cfg := network.Config{Interfaces: []network.Interface{{ID: "guest", Name: "brguest", Role: "lan"}}}
	if err := validateGuestBinding(cfg, guest); err != nil {
		t.Fatal(err)
	}
	cfg.Interfaces[0].Management = true
	if err := validateGuestBinding(cfg, guest); err == nil {
		t.Fatal("legacy management link intercepted")
	}
	cfg.Interfaces[0].Management = false
	cfg.Management = &network.ManagementPolicy{Rules: []network.ManagementRule{{Interface: "guest"}}}
	if err := validateGuestBinding(cfg, guest); err == nil {
		t.Fatal("explicit management grant intercepted")
	}
	if err := GuestNetworkGuard(nil)(context.Background(), guest); err == nil {
		t.Fatal("missing network authority accepted")
	}
}

func activePortalHost(t *testing.T, nft *fakePortalNFT) *PortalHost {
	t.Helper()
	h := portalHost(t, nft)
	cfg := h.Status().Config
	cfg.Enabled = true
	if err := h.Configure(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	return h
}
func TestDisabledPortalDoesNotReportGuestAccessGranted(t *testing.T) {
	h := portalHost(t, &fakePortalNFT{})
	if _, err := h.AuthorizeSession(context.Background(), "198.51.100.42", ""); err == nil {
		t.Fatal("disabled portal reported authorization")
	}
	if len(h.Status().Sessions) != 0 {
		t.Fatal("disabled portal published a grant")
	}
}

func TestHotelReadbackRedactsLegacyAccessCodesWithoutErasingStore(t *testing.T) {
	h, err := OpenHotelHost(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.model.Rooms = []hotel.Room{{ID: "room-legacy", InterfaceID: "guest", AccessCode: "synthetic-not-an-active-credential"}}
	if err = h.persist(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenHotelHost(h.dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	projection, _ := reopened.Model()
	if len(projection.Rooms) != 1 || projection.Rooms[0].AccessCode != "" {
		t.Fatal("read projection disclosed legacy access code")
	}
	raw, err := os.ReadFile(filepath.Join(h.dir, "rooms.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("synthetic-not-an-active-credential")) {
		t.Fatal("readback modified authoritative legacy record")
	}
}
