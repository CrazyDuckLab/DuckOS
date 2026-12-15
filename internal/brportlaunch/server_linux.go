//go:build linux

// brportlaunch/server_linux.go: the root-side launcher daemon. It
// listens on a Unix socket in an agent-owned directory, drops every
// connection whose SO_PEERCRED uid does not match the Agent uid, and
// executes the allow-listed bridge(8) invocations with a fixed
// binary, argv-only arguments and a hard per-command deadline.
//
// Mutation scoping: brport-set / fdb-add / fdb-del refuse any port
// that is not currently a bridge member. Membership is verified
// through /sys/class/net/<port>/brport immediately before the
// mutation, so the window for a raced rename is one syscall wide
// and the flag change itself is netlink-atomic.
package brportlaunch

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Server configuration and runtime bounds.
type Server struct {
	// BridgeBinary is the fixed bridge(8) path. Empty resolves to
	// /usr/sbin/bridge.
	BridgeBinary string
	// AgentUID is the only peer uid accepted. Zero means "the uid
	// the process started with".
	AgentUID int
	// ExecTimeout bounds one bridge invocation.
	ExecTimeout time.Duration
	// Run overrides command execution (tests). Nil uses the
	// production exec path.
	Run func(ctx context.Context, args []string) ([]byte, error)
	// CheckBrport overrides bridge-membership verification (tests).
	// Nil checks /sys/class/net/<port>/brport.
	CheckBrport func(port string) error
	// IpBinary is the fixed ip(8) path for VXLAN ops. Empty resolves
	// to /usr/sbin/ip.
	IpBinary string
	// OwnedVxlanPath is the ownership journal: the canonical names of
	// every VXLAN device this launcher created, plus the durable
	// creation intents (CA-006). Empty disables the VXLAN ops
	// (fail-closed) — including the creation.
	OwnedVxlanPath string
	// AllowTestDir bypasses the root-owned socket-directory check
	// for in-process test harnesses; production never sets it.
	AllowTestDir bool

	listener net.Listener
	closing  atomic.Bool
	// maxConcurrent bounds the launcher against connection floods.
	maxConcurrent chan struct{}
	// mu serializes the ownership-journal mutations so concurrent
	// connections cannot interleave intent/record/forget rewrites
	// (CA-006).
	mu sync.Mutex
}

// ServerExecTimeout is the production per-command deadline.
const ServerExecTimeout = 15 * time.Second

// serverMaxConcurrent bounds in-flight commands.
const serverMaxConcurrent = 8

// Listen validates the socket directory (root-owned, not
// group-writable), removes a stale socket only when it is ours, and
// starts listening.
func (s *Server) Listen(path string) error {
	if path == "" {
		path = DefaultSocket
	}
	dir := dirOf(path)
	st, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("brportlaunch: socket dir: %w", err)
	}
	if !s.AllowTestDir && (!st.IsDir() || st.Mode().Perm()&0o022 != 0 || statUID(st) != 0) {
		return errors.New("brportlaunch: socket dir must be root-owned and not group/world-writable")
	}
	if !st.IsDir() {
		return errors.New("brportlaunch: socket dir is not a directory")
	}
	if _, err := os.Stat(path); err == nil {
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("brportlaunch: remove stale socket: %w", err)
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return fmt.Errorf("brportlaunch: listen: %w", err)
	}
	if err := os.Chmod(path, 0o660); err != nil {
		_ = ln.Close()
		return fmt.Errorf("brportlaunch: chmod socket: %w", err)
	}
	s.listener = ln
	if s.ExecTimeout <= 0 {
		s.ExecTimeout = ServerExecTimeout
	}
	s.maxConcurrent = make(chan struct{}, serverMaxConcurrent)
	return nil
}

// Serve accepts and handles connections until Close. Every accepted
// connection is peer-cred checked before any byte is read.
func (s *Server) Serve() error {
	if s.listener == nil {
		return errors.New("brportlaunch: not listening")
	}
	// CA-006: bound the crash window left by an interrupted VXLAN
	// creation before serving any request.
	s.sweepPendingVxlanIntents()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			if s.closing.Load() {
				return nil
			}
			return err
		}
		uid, err := peerUID(conn)
		if err != nil || uid != s.agentUID() {
			_ = conn.Close()
			continue
		}
		go s.handle(conn)
	}
}

// Close stops the listener.
func (s *Server) Close() error {
	s.closing.Store(true)
	if s.listener != nil {
		return s.listener.Close()
	}
	return nil
}

func (s *Server) agentUID() int {
	if s.AgentUID != 0 {
		return s.AgentUID
	}
	return os.Getuid()
}

func (s *Server) handle(conn net.Conn) {
	defer conn.Close()
	select {
	case s.maxConcurrent <- struct{}{}:
		defer func() { <-s.maxConcurrent }()
	default:
		_ = EncodeFrame(conn, Response{Error: "launcher busy"})
		return
	}
	for {
		var req Request
		if err := DecodeFrame(conn, &req); err != nil {
			return
		}
		resp := s.ServeRequest(context.Background(), req)
		if err := EncodeFrame(conn, resp); err != nil {
			return
		}
	}
}

// ServeRequest validates and executes one operation. Mutation ops
// verify bridge membership (or VXLAN ownership) first; the read ops
// run unconditioned.
func (s *Server) ServeRequest(ctx context.Context, req Request) Response {
	steps, err := ValidateRequest(req)
	if err != nil {
		return Response{Error: err.Error()}
	}
	if req.Op == OpBrportSet || req.Op == OpFDBAdd || req.Op == OpFDBDel {
		if err := s.brportExists(req.Port); err != nil {
			return Response{Error: err.Error()}
		}
	}
	// VXLAN mutation ownership: only links this launcher created may be
	// modified or destroyed — no arbitrary host interface deletion.
	switch req.Op {
	case OpVxlanAdd:
		// The underlay device must exist before the link is created.
		if err := s.ifaceExists(req.Dev); err != nil {
			return Response{Error: err.Error()}
		}
		// CA-006: the durable ownership store must be ready before any
		// effect. The creation intent is journaled (and fsynced)
		// first, so a crash between the creation commands leaves
		// bounded owned evidence instead of an unmanageable link.
		if err := s.journalVxlanIntent(req.VxlanName); err != nil {
			return Response{Error: "vxlan " + req.VxlanName + " not created: ownership journal unavailable: " + err.Error()}
		}
	case OpVxlanDel, OpVxlanAttach, OpVxlanDetach, OpVxlanFDB:
		if !s.vxlanOwned(req.VxlanName) {
			// A DELETE of an ABSENT device needs no ownership evidence:
			// there is nothing foreign to destroy, and staged-intent
			// recovery must converge even when the ownership journal
			// was lost with the state directory (two-VM witness: the
			// whole VXLAN surface stayed fail-closed because the undo
			// of an absent vxlan10 refused forever).
			if req.Op == OpVxlanDel && s.ifaceExists(req.VxlanName) != nil {
				return Response{OK: true, Output: "absent device; delete satisfied"}
			}
			return Response{Error: "vxlan " + req.VxlanName + " was not created by this launcher; ownership journal required"}
		}
		if req.Op == OpVxlanAttach {
			if err := s.ifaceExists(req.Bridge); err != nil {
				return Response{Error: err.Error()}
			}
		}
	}
	var combined strings.Builder
	for _, step := range steps {
		out, err := s.run(ctx, step)
		combined.Write(out)
		combined.WriteByte('\n')
		if err != nil {
			reason := strings.TrimSpace(err.Error())
			if len(reason) > 240 {
				reason = reason[:240]
			}
			return Response{Error: reason, Output: bounded([]byte(combined.String()))}
		}
	}
	// Post-apply ownership bookkeeping (CA-006): the durable ownership
	// record is part of the operation's contract — a creation whose
	// record cannot be made durable is reported as the failure it is,
	// never as a success; the intent journal keeps the evidence.
	switch req.Op {
	case OpVxlanAdd:
		if err := s.recordVxlanOwned(req.VxlanName); err != nil {
			return Response{Error: "vxlan created but the ownership record failed: " + err.Error() + " (the intent journal keeps the creation evidence)", Output: bounded([]byte(combined.String()))}
		}
		s.clearVxlanIntent(req.VxlanName)
	case OpVxlanDel:
		if err := s.forgetVxlan(req.VxlanName); err != nil {
			return Response{Error: "vxlan deleted but the ownership record update failed: " + err.Error(), Output: bounded([]byte(combined.String()))}
		}
	}
	return Response{OK: true, Output: bounded([]byte(combined.String()))}
}

// ifaceExists verifies an interface exists in the launcher's network
// namespace. sysfs is not netns-aware across mounts, so the authority
// is ip(8) itself.
func (s *Server) ifaceExists(name string) error {
	if s.CheckBrport != nil {
		// Test seam: accept any canonical name.
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.ExecTimeout)
	defer cancel()
	if _, err := s.run(ctx, ExecStep{Binary: "ip", Args: []string{"link", "show", "dev", name}}); err != nil {
		return errors.New("interface " + name + " does not exist in the launcher namespace")
	}
	return nil
}

func (s *Server) brportExists(port string) error {
	if s.CheckBrport != nil {
		return s.CheckBrport(port)
	}
	if _, err := os.Stat("/sys/class/net/" + port + "/brport"); err != nil {
		return errors.New("port " + port + " is not a bridge member; the launcher only mutates bridge ports")
	}
	return nil
}

func (s *Server) run(ctx context.Context, step ExecStep) ([]byte, error) {
	args := step.Args
	var binary string
	switch step.Binary {
	case "ip":
		binary = s.IpBinary
		if binary == "" {
			binary = "/usr/sbin/ip"
		}
	default:
		binary = s.BridgeBinary
		if binary == "" {
			binary = "/usr/sbin/bridge"
		}
	}
	if s.Run != nil {
		return s.Run(ctx, args)
	}
	ctx2, cancel := context.WithTimeout(ctx, s.ExecTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx2, binary, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin", "LANG=C", "LC_ALL=C"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.TrimSpace(string(out)) == "" {
			return out, fmt.Errorf("bridge %s failed: %v", strings.Join(args, " "), err)
		}
		return out, errors.New(strings.TrimSpace(string(out)))
	}
	return out, nil
}

// vxlanOwned reports whether the device is in the ownership journal.
func (s *Server) vxlanOwned(name string) bool {
	if s.OwnedVxlanPath == "" {
		return false
	}
	raw, err := os.ReadFile(s.OwnedVxlanPath)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == name {
			return true
		}
	}
	return false
}

// journalVxlanIntent durably records that the launcher is about to
// create the named VXLAN device. It must succeed before any kernel
// effect (CA-006): without durable evidence a crash between the
// creation commands would leave an unowned, unmanageable link. An
// unset journal path refuses the creation (fail-closed).
func (s *Server) journalVxlanIntent(name string) error {
	if s.OwnedVxlanPath == "" {
		return errors.New("ownership journal path is not configured")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return vxlanJournalAppend(s.OwnedVxlanPath, "intent "+name)
}

// appendVxlanJournalLine appends one line and fsyncs it, so the
// evidence survives a crash.
func appendVxlanJournalLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(line + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// vxlanJournalAppend is the journal-append seam (RA fixture
// classification): the mapped-root lab holds DAC_OVERRIDE, so a
// chmod-based read-only simulation does NOT reproduce a real EROFS —
// tests inject the I/O fault here instead of relying on directory
// modes that root can write through. Production always uses the real
// append; the actual EROFS/uid/capabilities context is witnessed by
// the native read-only-mount gate, not by these unit tests.
var vxlanJournalAppend = appendVxlanJournalLine

// vxlanJournalReplace is the journal-rewrite seam (forgetVxlan /
// clearVxlanIntent full-document writes), same rationale.
var vxlanJournalReplace = func(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

// recordVxlanOwned appends the device to the ownership journal. The
// caller surfaces an error: a creation without a durable ownership
// record is an unknown state, never a success.
func (s *Server) recordVxlanOwned(name string) error {
	if s.OwnedVxlanPath == "" {
		return errors.New("ownership journal path is not configured")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return vxlanJournalAppend(s.OwnedVxlanPath, name)
}

// forgetVxlan removes the device from the ownership journal. The
// caller surfaces an error: a deletion whose journal update fails
// leaves an unknown state that must be reported, never hidden.
func (s *Server) forgetVxlan(name string) error {
	if s.OwnedVxlanPath == "" {
		return errors.New("ownership journal path is not configured")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.OwnedVxlanPath)
	if err != nil {
		return err
	}
	var kept []string
	for _, line := range strings.Split(string(raw), "\n") {
		if l := strings.TrimSpace(line); l != "" && l != name {
			kept = append(kept, l)
		}
	}
	return vxlanJournalReplace(s.OwnedVxlanPath, []byte(strings.Join(kept, "\n")+"\n"))
}

// clearVxlanIntent drops the pending creation-intent lines for name
// (the creation completed and the ownership record exists). Best
// effort: a leftover intent line is harmless evidence the restart
// sweep resolves (it never deletes a completed link).
func (s *Server) clearVxlanIntent(name string) {
	if s.OwnedVxlanPath == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.OwnedVxlanPath)
	if err != nil {
		return
	}
	intent := "intent " + name
	var kept []string
	for _, line := range strings.Split(string(raw), "\n") {
		if l := strings.TrimSpace(line); l != "" && l != intent {
			kept = append(kept, l)
		}
	}
	_ = vxlanJournalReplace(s.OwnedVxlanPath, []byte(strings.Join(kept, "\n")+"\n"))
}

// sweepPendingVxlanIntents bounds the crash window of an interrupted
// VXLAN creation (CA-006). An intent line without a matching ownership
// record means this launcher began creating that device and never
// completed it durably, so the only link the restart may remove is
// exactly that partial one. Deletion failures are logged and retried
// on the next restart — never hidden, and never applied to a link the
// launcher completed.
func (s *Server) sweepPendingVxlanIntents() {
	if s.OwnedVxlanPath == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.OwnedVxlanPath)
	if err != nil {
		return // no journal yet: nothing to sweep
	}
	completed := map[string]bool{}
	pending := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		l := strings.TrimSpace(line)
		switch {
		case l == "":
		case strings.HasPrefix(l, "intent "):
			pending[strings.TrimPrefix(l, "intent ")] = true
		default:
			completed[l] = true
		}
	}
	resolved := map[string]bool{}
	for name := range pending {
		if completed[name] {
			resolved[name] = true
			continue
		}
		if !VxlanNamePattern.MatchString(name) {
			log.Printf("brportlaunch: ownership journal intent %q is not a canonical vxlan name; leaving it for the operator", name)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), s.execTimeoutOrDefault())
		out, err := s.run(ctx, ExecStep{Binary: "ip", Args: []string{"link", "del", name}})
		cancel()
		// A "Cannot find device" answer means the interrupted creation
		// never produced the link; the intent is consumed either way.
		if err != nil && !strings.Contains(err.Error()+" "+string(out), "Cannot find device") {
			log.Printf("brportlaunch: partial vxlan %s not removable: %v %s", name, err, strings.TrimSpace(string(out)))
			continue
		}
		if err == nil {
			log.Printf("brportlaunch: removed the partial vxlan %s left by an interrupted creation", name)
		}
		resolved[name] = true
	}
	if len(resolved) == 0 {
		return
	}
	var kept []string
	for _, line := range strings.Split(string(raw), "\n") {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		if strings.HasPrefix(l, "intent ") && resolved[strings.TrimPrefix(l, "intent ")] {
			continue
		}
		kept = append(kept, l)
	}
	_ = os.WriteFile(s.OwnedVxlanPath, []byte(strings.Join(kept, "\n")+"\n"), 0o600)
}

func (s *Server) execTimeoutOrDefault() time.Duration {
	if s.ExecTimeout <= 0 {
		return ServerExecTimeout
	}
	return s.ExecTimeout
}

func bounded(out []byte) string {
	if len(out) > MaxOutputBytes {
		out = out[:MaxOutputBytes]
	}
	return string(out)
}

func dirOf(path string) string {
	i := strings.LastIndexByte(path, '/')
	if i <= 0 {
		return "/"
	}
	return path[:i]
}

func statUID(st os.FileInfo) uint64 {
	if st.Sys() == nil {
		return 0
	}
	if uid, ok := st.Sys().(*syscall.Stat_t); ok {
		return uint64(uid.Uid)
	}
	return 0
}

// peerUID extracts the SO_PEERCRED uid of a Unix connection.
func peerUID(conn net.Conn) (int, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return -1, errors.New("brportlaunch: non-unix peer")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return -1, err
	}
	var credential *syscall.Ucred
	var inner error
	if err := raw.Control(func(fd uintptr) {
		credential, inner = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil {
		return -1, err
	}
	if inner != nil {
		return -1, inner
	}
	if credential == nil {
		return -1, errors.New("brportlaunch: no peer credential")
	}
	return int(credential.Uid), nil
}
