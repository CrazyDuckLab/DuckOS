//go:build linux

// qos/adapter_launcher_linux.go: the launcher-backed Executor. The
// agent runs with an empty capability bounding set, so every tc
// mutation and observation travels through the scoped duck-tc-
// launcher (CAP_NET_ADMIN, closed allowlist over owned handles).
// The adapter keeps the exact argv semantics of the direct runner;
// only the transport changes.
package qos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/CrazyDuckLab/DuckOS/internal/tclaunch"
)

// LauncherExecutor executes tc operations through the scoped
// launcher client. argv[0] is the conventional binary name and is
// stripped, matching ExecRunner.
type LauncherExecutor struct {
	client *tclaunch.Client
}

// NewLauncherExecutor wires the production transport.
func NewLauncherExecutor(client *tclaunch.Client) *LauncherExecutor {
	return &LauncherExecutor{client: client}
}

// Run executes one tc argv through the launcher.
func (e *LauncherExecutor) Run(ctx context.Context, argv []string) error {
	if len(argv) == 0 {
		return errors.New("qos: empty argv")
	}
	if err := e.client.Mutate(ctx, argv[1:]...); err != nil {
		return fmt.Errorf("qos: launcher refused %v: %w", argv[1:], err)
	}
	return nil
}

// Observe reads qdisc/class/filter state through the launcher.
func (e *LauncherExecutor) Observe(ctx context.Context, link string) (json.RawMessage, error) {
	out, err := e.client.Observe(ctx, link)
	if err != nil {
		return nil, fmt.Errorf("qos: launcher observation failed: %w", err)
	}
	// The launcher concatenates qdisc/class/filter JSON documents;
	// re-frame them into the canonical state map the ownership
	// proof expects.
	return combineObservation(out)
}

// combineObservation parses the concatenated tc JSON listings into
// the canonical {qdisc, class, filter} document. A parse failure is
// an error, never an empty state.
func combineObservation(raw string) (json.RawMessage, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	state := map[string][]map[string]any{}
	kinds := []string{"qdisc", "class", "filter"}
	for _, kind := range kinds {
		var rows []map[string]any
		if err := dec.Decode(&rows); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, errors.New("qos: invalid launcher observation")
		}
		for _, row := range rows {
			delete(row, "refcnt")
			delete(row, "stats")
			delete(row, "stats2")
		}
		state[kind] = rows
	}
	return json.Marshal(state)
}

// LauncherAvailable reports whether the scoped launcher is reachable.
func LauncherAvailable() bool { return tclaunch.NewClient().Available() }
