//go:build !linux

// frr/runtime_unsupported.go: the honest unsupported stub for
// non-Linux hosts. FRR daemons, netns and /run/frr pathspaces are
// Linux-only, while bootstrap explicitly supports Darwin for
// development — so the shared frr surface must compile everywhere,
// but the privileged lifecycle must never pretend to succeed.
//
// NewRuntime refuses on non-Linux hosts; no constructor on this
// platform can produce a live Runtime, so the remaining methods are
// the compile-time surface consumed by the platform-neutral Safe
// Apply adapter (safeapply.go) and the Agent host (agent/frr_host.go)
// — and every one of them answers with the same honest refusal (or a
// truthful zero value). Linux-only tests skip explicitly on non-Linux
// hosts; nothing here fakes a successful privileged operation.
package frr

import (
	"context"
	"errors"
)

// errUnsupported is the single honest answer for every privileged FRR
// operation on non-Linux hosts.
var errUnsupported = errors.New("frr: runtime requires Linux; FRR daemons, netns and /run/frr pathspaces are unsupported on this platform")

// Runtime mirrors the shared surface of the Linux runtime: the
// pathspace and sockDir fields the platform-neutral Safe Apply
// adapter reads, plus the methods the Agent host references. It can
// only be constructed as a zero value (NewRuntime refuses); every
// privileged operation refuses honestly.
type Runtime struct {
	pathspace string
	sockDir   string
}

// NewRuntime refuses on non-Linux hosts. It never creates
// directories, never looks up users, and never starts daemons; the
// Linux runtime (runtime_linux.go) owns the real lifecycle.
func NewRuntime(_, _ string, _ *Manager) (*Runtime, error) {
	return nil, errUnsupported
}

// Apply refuses: no privileged FRR mutation can succeed here.
func (r *Runtime) Apply(context.Context, Config) error { return errUnsupported }

// Rollback refuses: there is no runtime state to roll back.
func (r *Runtime) Rollback(context.Context, string) error { return errUnsupported }

// daemonsAlive reports false honestly: no daemons exist here. (The
// exported DaemonsAlive wrapper lives in safeapply.go and calls this.)
func (r *Runtime) daemonsAlive() bool { return false }

// Stop is a no-op: the stub never starts daemons.
func (r *Runtime) Stop() {}

// MarshalStatus refuses: there is no live runtime state to report.
func (r *Runtime) MarshalStatus(string) ([]byte, error) { return nil, errUnsupported }

// MarshalLifecycle refuses: no lifecycle transitions happen here.
func (r *Runtime) MarshalLifecycle(string, string) ([]byte, error) { return nil, errUnsupported }

// ManagerConfig returns the zero configuration honestly: no manager
// is wired on this platform.
func (r *Runtime) ManagerConfig() Config { return Config{} }

// ManagerPreviousConfig returns the zero configuration honestly.
func (r *Runtime) ManagerPreviousConfig() Config { return Config{} }
