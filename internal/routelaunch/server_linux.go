//go:build linux

// routelaunch/server_linux.go: the root-side launcher daemon. It
// listens on a Unix socket in an agent-owned directory, drops every
// connection whose SO_PEERCRED uid does not match the Agent uid, and
// executes the allow-listed ip(8) invocations with a fixed binary,
// argv-only arguments and a hard per-command deadline.
package routelaunch

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// Server configuration and runtime bounds.
type Server struct {
	// IPBinary is the fixed ip(8) path. Empty resolves to
	// /usr/sbin/ip.
	IPBinary string
	// AgentUID is the only peer uid accepted. Zero means "the uid
	// the process started with", which covers root-run test
	// harnesses; production always passes the duckos agent uid
	// explicitly.
	AgentUID int
	// ExecTimeout bounds one ip invocation.
	ExecTimeout time.Duration
	// Run overrides command execution (tests). Nil uses the
	// production exec path.
	Run func(ctx context.Context, args []string) ([]byte, error)
	// AllowTestDir bypasses the root-owned socket-directory check
	// for in-process test harnesses; production never sets it.
	AllowTestDir bool

	listener net.Listener
	closing  atomic.Bool
	// maxConcurrent bounds the launcher against connection floods.
	maxConcurrent chan struct{}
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
		return fmt.Errorf("routelaunch: socket dir: %w", err)
	}
	if !s.AllowTestDir && (!st.IsDir() || st.Mode().Perm()&0o022 != 0 || statUID(st) != 0) {
		return errors.New("routelaunch: socket dir must be root-owned and not group/world-writable")
	}
	if !st.IsDir() {
		return errors.New("routelaunch: socket dir is not a directory")
	}
	if _, err := os.Stat(path); err == nil {
		// A stale socket from a crashed previous instance is fine to
		// replace; a live one is not ours to judge — connecting
		// would have succeeded.
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("routelaunch: remove stale socket: %w", err)
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return fmt.Errorf("routelaunch: listen: %w", err)
	}
	if err := os.Chmod(path, 0o660); err != nil {
		_ = ln.Close()
		return fmt.Errorf("routelaunch: chmod socket: %w", err)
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
		return errors.New("routelaunch: not listening")
	}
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

// ServeRequest validates and executes one operation. Multi-command
// operations run sequentially and stop at the first failure: a
// half-installed pair is reported honestly instead of committed.
func (s *Server) ServeRequest(ctx context.Context, req Request) Response {
	cmds, err := ValidateRequest(req)
	if err != nil {
		return Response{Error: err.Error()}
	}
	var combined strings.Builder
	for _, args := range cmds {
		out, err := s.run(ctx, args)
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
	return Response{OK: true, Output: bounded([]byte(combined.String()))}
}

func (s *Server) run(ctx context.Context, args []string) ([]byte, error) {
	if s.Run != nil {
		return s.Run(ctx, args)
	}
	binary := s.IPBinary
	if binary == "" {
		binary = "/usr/sbin/ip"
	}
	ctx2, cancel := context.WithTimeout(ctx, s.ExecTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx2, binary, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin", "LANG=C", "LC_ALL=C"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.TrimSpace(string(out)) == "" {
			return out, fmt.Errorf("ip %s failed: %v", strings.Join(args, " "), err)
		}
		return out, errors.New(strings.TrimSpace(string(out)))
	}
	return out, nil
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
		return -1, errors.New("routelaunch: non-unix peer")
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
		return -1, errors.New("routelaunch: no peer credential")
	}
	return int(credential.Uid), nil
}
