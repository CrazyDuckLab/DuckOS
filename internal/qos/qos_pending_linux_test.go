//go:build linux

package qos

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/tclaunch"
)

type acceptanceTC struct {
	ownedFake
	launcher *tclaunch.Server
	t        *testing.T
}

func (k *acceptanceTC) Run(ctx context.Context, args []string) error {
	result := k.launcher.ServeRequest(ctx, tclaunch.Request{Op: tclaunch.OpMutate, Link: "test0", Args: args[1:]})
	k.t.Logf("launcher %v -> ok=%v error=%s", args, result.OK, result.Error)
	if !result.OK {
		return errors.New(result.Error)
	}
	return nil
}

func TestAcceptanceUndoFirstPendingThroughLauncher(t *testing.T) {
	ctx := context.Background()
	k := &acceptanceTC{t: t}
	k.launcher = tclaunch.NewServer(tclaunch.ServerConfig{Run: func(ctx context.Context, args []string) ([]byte, error) {
		if args[0] == "-j" {
			raw, err := k.Observe(ctx, "test0")
			if err != nil {
				return nil, err
			}
			var m map[string]json.RawMessage
			if err = json.Unmarshal(raw, &m); err != nil {
				return nil, err
			}
			return m["qdisc"], nil
		}
		return nil, k.ownedFake.Run(ctx, append([]string{"tc"}, args...))
	}})
	r, err := OpenOwnedRunner(t.TempDir(), k)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	c, err := NewController(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Apply(ctx, ownedPlan()); err != nil {
		t.Fatalf("setup apply: %v", err)
	}
	if _, err = c.Rollback(ctx); err != nil {
		t.Fatalf("first pending rollback: %v", err)
	}
	raw, err := k.Observe(ctx, "test0")
	if err != nil || !baseline(raw) {
		t.Fatalf("baseline not restored, %s, %v", raw, err)
	}
}

// The remaining F2 branches through the REAL launcher on a one-shot
// dummy interface: expiry with the page gone, a partial failure, a
// restart while pending, and a competing confirm. The ownership and
// foreign-state refusals are the shipped contract (owned_linux apply).
func TestAcceptancePendingBranchesThroughLauncher(t *testing.T) {
	ctx := context.Background()
	newRig := func(t *testing.T) (*Controller, *acceptanceTC) {
		k := &acceptanceTC{t: t}
		k.launcher = tclaunch.NewServer(tclaunch.ServerConfig{Run: func(ctx context.Context, args []string) ([]byte, error) {
			if args[0] == "-j" {
				raw, err := k.Observe(ctx, "test0")
				if err != nil {
					return nil, err
				}
				var m map[string]json.RawMessage
				if err = json.Unmarshal(raw, &m); err != nil {
					return nil, err
				}
				return m["qdisc"], nil
			}
			return nil, k.ownedFake.Run(ctx, append([]string{"tc"}, args...))
		}})
		r, err := OpenOwnedRunner(t.TempDir(), k)
		if err != nil {
			t.Fatal(err)
		}
		c, err := NewController(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Close() })
		return c, k
	}

	t.Run("expiry with the page closed restores baseline and admits the next apply", func(t *testing.T) {
		prev := confirmWindow
		SetConfirmWindow(1200 * time.Millisecond)
		defer SetConfirmWindow(prev)
		c, k := newRig(t)
		if _, err := c.Apply(ctx, ownedPlan()); err != nil {
			t.Fatalf("apply: %v", err)
		}
		// The operator walks away: no confirm, no rollback.
		time.Sleep(1400 * time.Millisecond)
		if _, err := c.Confirm(ctx); err == nil {
			t.Fatal("confirm after expiry must fail")
		}
		raw, err := k.Observe(ctx, "test0")
		if err != nil || !baseline(raw) {
			t.Fatalf("baseline not restored after expiry: %s %v", raw, err)
		}
		if _, err := c.Apply(ctx, ownedPlan()); err != nil {
			t.Fatalf("next apply after expiry: %v", err)
		}
		out, err := c.Confirm(ctx)
		if err != nil {
			t.Fatalf("confirm: %v", err)
		}
		if out.AwaitingConfirm {
			t.Fatal("confirm must commit")
		}
	})

	t.Run("partial failure restores the prior state without recovery debt", func(t *testing.T) {
		c, k := newRig(t)
		if _, err := c.Apply(ctx, partialPlan()); err != nil {
			// The guarded rollback compensates the partial apply; the
			// surface stays explainable, not bricked.
			if _, pe := c.PreviewState(ctx); pe != nil {
				t.Fatalf("preview must stay available: %v", pe)
			}
		}
		raw, err := k.Observe(ctx, "test0")
		if err != nil || !baseline(raw) {
			t.Fatalf("baseline not restored after partial failure: %s %v", raw, err)
		}
		// No recovery debt: the next apply is admitted.
		if _, err := c.Apply(ctx, ownedPlan()); err != nil {
			t.Fatalf("next apply after partial failure: %v", err)
		}
		out, err := c.Confirm(ctx)
		if err != nil || out.AwaitingConfirm {
			t.Fatalf("confirm after partial-failure recovery: %v %v", out, err)
		}
	})

	t.Run("restart while pending keeps the confirm window alive", func(t *testing.T) {
		dir := t.TempDir()
		// ONE kernel across the restart: the fake tc surface survives
		// the agent process exit the way the real kernel does.
		k := &acceptanceTC{t: t}
		k.launcher = tclaunch.NewServer(tclaunch.ServerConfig{Run: func(ctx context.Context, args []string) ([]byte, error) {
			if args[0] == "-j" {
				raw, err := k.Observe(ctx, "test0")
				if err != nil {
					return nil, err
				}
				var m map[string]json.RawMessage
				if err = json.Unmarshal(raw, &m); err != nil {
					return nil, err
				}
				return m["qdisc"], nil
			}
			return nil, k.ownedFake.Run(ctx, append([]string{"tc"}, args...))
		}})
		mk := func(t *testing.T) (*Controller, io.Closer) {
			r, err := OpenOwnedRunner(dir, k)
			if err != nil {
				t.Fatal(err)
			}
			c, err := NewController(r)
			if err != nil {
				t.Fatal(err)
			}
			return c, r
		}
		c1, closer1 := mk(t)
		if _, err := c1.Apply(ctx, ownedPlan()); err != nil {
			t.Fatalf("apply: %v", err)
		}
		// The agent process exits (the flock releases with it) and the
		// fresh one opens the SAME journal.
		if err := closer1.Close(); err != nil {
			t.Fatalf("first runner close: %v", err)
		}
		c2, closer2 := mk(t)
		defer closer2.Close()
		out, err := c2.Confirm(ctx)
		if err != nil {
			t.Fatalf("confirm after restart: %v", err)
		}
		if out.AwaitingConfirm {
			t.Fatal("confirm after restart must commit")
		}
	})

	t.Run("competing confirm: one wins, the second is an honest refusal", func(t *testing.T) {
		c, k := newRig(t)
		if _, err := c.Apply(ctx, ownedPlan()); err != nil {
			t.Fatalf("apply: %v", err)
		}
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_, errs[i] = c.Confirm(ctx)
			}(i)
		}
		wg.Wait()
		wins := 0
		for _, err := range errs {
			if err == nil {
				wins++
			}
		}
		if wins != 1 {
			t.Fatalf("exactly one confirm must win, got %d (%v / %v)", wins, errs[0], errs[1])
		}
		raw, err := k.Observe(ctx, "test0")
		if err != nil {
			t.Fatal(err)
		}
		var state map[string][]map[string]any
		if err := json.Unmarshal(raw, &state); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, q := range state["qdisc"] {
			if q["kind"] == "fq_codel" && q["handle"] == "1:" {
				found = true
			}
		}
		if !found {
			t.Fatalf("winner must leave the plan installed: %s", raw)
		}
	})
}
