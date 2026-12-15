//go:build linux

// ownership_test.go: the CA-006 ownership contract — the durable
// ownership store must be ready before any VXLAN creation effect, the
// intent must be journaled before the kernel commands, the completion
// record is part of the operation's success contract, and the restart
// sweep removes only the launcher's own partial link.
package brportlaunch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func auditAddRequest(name string) Request {
	return Request{Op: OpVxlanAdd, VxlanName: name, VNI: 100, Local: "10.0.0.1", Dev: "wan0"}
}

func TestVxlanAddRequiresReadyOwnershipJournalBeforeEffects(t *testing.T) {
	effects := 0
	newSrv := func(journal string) *Server {
		return &Server{
			Run: func(_ context.Context, _ []string) ([]byte, error) {
				effects++
				return []byte{}, nil
			},
			OwnedVxlanPath: journal,
			CheckBrport:    func(string) error { return nil },
		}
	}

	t.Run("unset journal refuses without effects", func(t *testing.T) {
		effects = 0
		srv := newSrv("")
		resp := srv.ServeRequest(context.Background(), auditAddRequest("vxlan-a"))
		if resp.OK {
			t.Fatal("an unset ownership journal must not report success")
		}
		if effects != 0 {
			t.Fatalf("the refusal must happen before any effect, effects=%d", effects)
		}
	})

	t.Run("missing parent refuses without effects", func(t *testing.T) {
		effects = 0
		srv := newSrv(filepath.Join(t.TempDir(), "absent-dir", "owned-vxlan"))
		resp := srv.ServeRequest(context.Background(), auditAddRequest("vxlan-a"))
		if resp.OK || effects != 0 {
			t.Fatalf("missing journal parent must refuse before effects: ok=%v effects=%d", resp.OK, effects)
		}
	})

	// The journal I/O fault stands in for the real EROFS/ENOSPC
	// witness: the mapped-root lab holds DAC_OVERRIDE, so chmod-based
	// read-only simulation does not reproduce a read-only filesystem
	// (root writes through 0500/0444 modes). The fault seam makes the
	// refusal deterministic on every host; the actual EROFS and the
	// uid/capabilities context are witnessed by the native
	// read-only-mount gate (RA fixture classification).
	t.Run("journal I/O fault refuses without effects", func(t *testing.T) {
		effects = 0
		journal := filepath.Join(t.TempDir(), "owned-vxlan")
		restore := vxlanJournalAppend
		vxlanJournalAppend = func(string, string) error {
			return syscall.EROFS
		}
		t.Cleanup(func() { vxlanJournalAppend = restore })
		srv := newSrv(journal)
		resp := srv.ServeRequest(context.Background(), auditAddRequest("vxlan-a"))
		if resp.OK || effects != 0 {
			t.Fatalf("an unwritable journal must refuse before effects: ok=%v effects=%d", resp.OK, effects)
		}
		if !strings.Contains(resp.Error, "ownership journal unavailable") {
			t.Fatalf("the refusal must name the journal, got %q", resp.Error)
		}
	})
}

func TestVxlanAddJournalsIntentBeforeEffectsAndRecordsCompletion(t *testing.T) {
	journal := filepath.Join(t.TempDir(), "owned-vxlan")
	var journalAtFirstEffect string
	srv := &Server{
		Run: func(_ context.Context, _ []string) ([]byte, error) {
			if journalAtFirstEffect == "" {
				raw, _ := os.ReadFile(journal)
				journalAtFirstEffect = string(raw)
			}
			return []byte{}, nil
		},
		OwnedVxlanPath: journal,
		CheckBrport:    func(string) error { return nil },
	}
	resp := srv.ServeRequest(context.Background(), auditAddRequest("vxlan-a"))
	if !resp.OK {
		t.Fatalf("happy-path add refused: %s", resp.Error)
	}
	if !strings.Contains(journalAtFirstEffect, "intent vxlan-a") {
		t.Fatalf("the intent must be durable before the first effect, journal at first effect: %q", journalAtFirstEffect)
	}
	raw, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "vxlan-a\n") || strings.Contains(string(raw), "intent vxlan-a") {
		t.Fatalf("the completed record must exist and the intent must be cleared, journal: %q", string(raw))
	}
	if !srv.vxlanOwned("vxlan-a") {
		t.Fatal("the created link must be owned")
	}
}

func TestVxlanAddStepFailureKeepsIntentEvidence(t *testing.T) {
	journal := filepath.Join(t.TempDir(), "owned-vxlan")
	srv := &Server{
		Run: func(_ context.Context, args []string) ([]byte, error) {
			if len(args) >= 2 && args[0] == "link" && args[1] == "set" {
				return []byte{}, errors.New("link up failed")
			}
			return []byte{}, nil
		},
		OwnedVxlanPath: journal,
		CheckBrport:    func(string) error { return nil },
	}
	resp := srv.ServeRequest(context.Background(), auditAddRequest("vxlan-a"))
	if resp.OK {
		t.Fatal("a partial creation must not report success")
	}
	if srv.vxlanOwned("vxlan-a") {
		t.Fatal("a partial creation must not be recorded as owned")
	}
	raw, err := os.ReadFile(journal)
	if err != nil || !strings.Contains(string(raw), "intent vxlan-a") {
		t.Fatalf("the intent evidence must survive the failure: %q %v", string(raw), err)
	}

	// Restart: the sweep removes exactly the launcher's own partial
	// link and consumes the intent.
	var swept []string
	srv2 := &Server{
		Run: func(_ context.Context, args []string) ([]byte, error) {
			swept = append(swept, strings.Join(args, " "))
			return []byte{}, nil
		},
		OwnedVxlanPath: journal,
	}
	srv2.sweepPendingVxlanIntents()
	if len(swept) != 1 || swept[0] != "link del vxlan-a" {
		t.Fatalf("the sweep must remove exactly the partial link, ran: %v", swept)
	}
	if srv2.vxlanOwned("vxlan-a") {
		t.Fatal("the swept intent must be consumed")
	}
}

func TestVxlanDelForgetFailureIsHonest(t *testing.T) {
	journal := filepath.Join(t.TempDir(), "owned-vxlan")
	srv := &Server{
		Run:            func(_ context.Context, _ []string) ([]byte, error) { return []byte{}, nil },
		OwnedVxlanPath: journal,
		CheckBrport:    func(string) error { return nil },
	}
	if resp := srv.ServeRequest(context.Background(), auditAddRequest("vxlan-a")); !resp.OK {
		t.Fatalf("setup add failed: %s", resp.Error)
	}
	restore := vxlanJournalReplace
	vxlanJournalReplace = func(string, []byte) error {
		return syscall.EROFS
	}
	t.Cleanup(func() { vxlanJournalReplace = restore })
	resp := srv.ServeRequest(context.Background(), Request{Op: OpVxlanDel, VxlanName: "vxlan-a"})
	if resp.OK {
		t.Fatal("a deletion whose ownership update fails must not report success")
	}
	if !strings.Contains(resp.Error, "ownership record update failed") {
		t.Fatalf("the refusal must name the ownership update, got %q", resp.Error)
	}
}
