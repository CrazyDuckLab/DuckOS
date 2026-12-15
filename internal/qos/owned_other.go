//go:build !linux

// qos/owned_other.go: honest unsupported stubs for the owned tc
// runner. The observation/ownership proof and every privileged tc
// mutation are Linux-only; nothing here pretends to succeed.
package qos

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/CrazyDuckLab/DuckOS/internal/tclaunch"
)

// TCObserver is the executor seam plus the kernel observation the
// ownership proof requires. The neutral composition root stores it;
// on non-Linux hosts the only implementation refuses honestly.
type TCObserver interface {
	Executor
	Observe(context.Context, string) (json.RawMessage, error)
}

// LauncherExecutor is the stub stand-in for the Linux launcher
// executor (adapter_launcher_linux.go). Every operation refuses.
type LauncherExecutor struct{}

// NewLauncherExecutor returns the refusing stub; the client argument
// is unused here.
func NewLauncherExecutor(_ *tclaunch.Client) *LauncherExecutor { return &LauncherExecutor{} }

// Run refuses honestly.
func (e *LauncherExecutor) Run(context.Context, []string) error {
	return errors.New("qos: tc mutations require Linux")
}

// Observe refuses honestly.
func (e *LauncherExecutor) Observe(context.Context, string) (json.RawMessage, error) {
	return nil, errors.New("qos: tc observation requires Linux")
}

// OwnedRunner is the stub stand-in for the Linux owned runner. It
// exists only so the neutral composition root type-checks; every
// Runner operation refuses, and OpenOwnedRunner never returns one.
type OwnedRunner struct{}

// Apply refuses honestly.
func (r *OwnedRunner) Apply(context.Context, Plan) (ApplyOutcome, error) {
	return ApplyOutcome{}, errors.New("qos: tc mutations require Linux")
}

// Rollback refuses honestly.
func (r *OwnedRunner) Rollback(context.Context, Plan, Plan) (ApplyOutcome, error) {
	return ApplyOutcome{}, errors.New("qos: tc mutations require Linux")
}

// State refuses honestly: there is no live queueing state here.
func (r *OwnedRunner) State(context.Context) (RunnerState, error) {
	return RunnerState{}, errors.New("qos: tc state requires Linux")
}

// OpenOwnedRunner refuses honestly: the durable ownership journal and
// its kernel reconciliation are Linux-only.
func OpenOwnedRunner(_ string, _ TCObserver) (*OwnedRunner, error) {
	return nil, errors.New("qos: owned runner requires Linux")
}
