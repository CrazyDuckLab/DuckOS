//go:build linux

// tclaunch/server_linux.go: the root-side tc launcher daemon. Same
// trust model as the nft and route launchers: agent-owned private
// socket directory, SO_PEERCRED uid gate, closed operation
// allowlist, fixed binary, bounded per-command deadline.
package tclaunch

import (
	"context"
	"encoding/json"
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

// ServerExecTimeout is the production per-command deadline.
const ServerExecTimeout = 15 * time.Second

// ServerMaxConcurrent bounds in-flight commands.
const ServerMaxConcurrent = 8

// ServerConfig is the launcher configuration.
type ServerConfig struct {
	// TCBinary is the fixed tc(8) path; empty resolves to
	// /usr/sbin/tc.
	TCBinary string
	// AgentUID is the only peer uid accepted; zero means this
	// process uid (covers root-run harnesses).
	AgentUID int
	// ExecTimeout bounds one tc invocation.
	ExecTimeout time.Duration
	// Run overrides command execution (tests).
	Run func(ctx context.Context, args []string) ([]byte, error)
	// AllowTestDir bypasses the root-owned socket-directory check
	// for in-process harnesses; production never sets it.
	AllowTestDir bool
}

// Server is the launcher daemon.
type Server struct {
	cfg       ServerConfig
	listener  net.Listener
	closing   atomic.Bool
	inflight  chan struct{}
	executing atomic.Bool
}

// NewServer wires the production daemon.
func NewServer(cfg ServerConfig) *Server {
	if cfg.ExecTimeout <= 0 {
		cfg.ExecTimeout = ServerExecTimeout
	}
	return &Server{cfg: cfg, inflight: make(chan struct{}, ServerMaxConcurrent)}
}

// Listen validates the socket directory and starts listening.
func (s *Server) Listen(path string) error {
	if path == "" {
		path = DefaultSocket
	}
	dir := dirOf(path)
	st, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("tclaunch: socket dir: %w", err)
	}
	if !s.cfg.AllowTestDir && (!st.IsDir() || st.Mode().Perm()&0o022 != 0 || statUID(st) != 0) {
		return errors.New("tclaunch: socket dir must be root-owned and not group/world-writable")
	}
	if !st.IsDir() {
		return errors.New("tclaunch: socket dir is not a directory")
	}
	if _, err := os.Stat(path); err == nil {
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("tclaunch: remove stale socket: %w", err)
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return fmt.Errorf("tclaunch: listen: %w", err)
	}
	if err := os.Chmod(path, 0o660); err != nil {
		_ = ln.Close()
		return fmt.Errorf("tclaunch: chmod socket: %w", err)
	}
	s.listener = ln
	return nil
}

// Serve accepts and handles connections until Close.
func (s *Server) Serve() error {
	if s.listener == nil {
		return errors.New("tclaunch: not listening")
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
	if s.cfg.AgentUID != 0 {
		return s.cfg.AgentUID
	}
	return os.Getuid()
}

func (s *Server) handle(conn net.Conn) {
	defer conn.Close()
	select {
	case s.inflight <- struct{}{}:
		defer func() { <-s.inflight }()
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

// ServeRequest validates and executes one operation.
func (s *Server) ServeRequest(ctx context.Context, req Request) Response {
	cmds, err := ValidateRequest(req)
	if err != nil {
		return Response{Error: err.Error()}
	}
	if req.Op == OpMutate {
		// Serialize readback and mutation; ownership cannot be checked in the
		// unprivileged caller alone. Never replace/delete a foreign root.
		if !s.executing.CompareAndSwap(false, true) {
			return Response{Error: "launcher busy"}
		}
		defer s.executing.Store(false)
		observed, err := s.run(ctx, []string{"-j", "qdisc", "show", "dev", req.Args[3]})
		if err != nil {
			return Response{Error: "qdisc ownership observation failed"}
		}
		var rows []struct {
			Handle string `json:"handle"`
			Kind   string `json:"kind"`
			Parent string `json:"parent"`
		}
		if json.Unmarshal(observed, &rows) != nil {
			return Response{Error: "invalid qdisc ownership observation"}
		}
		owned := false
		kernelDefault := false
		wantHandle := ""
		if len(req.Args) >= 7 {
			wantHandle = req.Args[6]
		}
		for _, row := range rows {
			if row.Parent != "" {
				continue
			}
			if row.Handle == wantHandle {
				owned = true
				continue
			}
			// The kernel's own defaults (noqueue on veth-style links;
			// mq + per-queue fq_codel on multiqueue NICs) carry no
			// operator intent and are replaceable — the kernel
			// re-installs them instantly after a teardown, so a strict
			// noqueue-only admission made the product's first apply on
			// such a device impossible (live witness: eth2, "foreign
			// root qdisc is not owned" on both the del and the add).
			switch row.Kind {
			case "noqueue", "mq", "fq_codel", "pfifo_fast", "fq", "cream":
				if row.Handle == "0:" {
					kernelDefault = true
					continue
				}
			}
			return Response{Error: "foreign root qdisc is not owned"}
		}
		if req.Args[1] == "del" && !owned && !kernelDefault {
			return Response{Error: "no owned root qdisc to delete"}
		}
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
			return Response{Error: reason, Output: boundedOut(combined.String())}
		}
	}
	return Response{OK: true, Output: boundedOut(combined.String())}
}

func (s *Server) run(ctx context.Context, args []string) ([]byte, error) {
	if s.cfg.Run != nil {
		return s.cfg.Run(ctx, args)
	}
	binary := s.cfg.TCBinary
	if binary == "" {
		binary = "/usr/sbin/tc"
	}
	ctx2, cancel := context.WithTimeout(ctx, s.cfg.ExecTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx2, binary, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin", "LANG=C", "LC_ALL=C"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.TrimSpace(string(out)) == "" {
			return out, fmt.Errorf("tc %s failed: %v", strings.Join(args, " "), err)
		}
		return out, errors.New(strings.TrimSpace(string(out)))
	}
	return out, nil
}

func boundedOut(out string) string {
	if len(out) > MaxOutputBytes {
		return out[:MaxOutputBytes]
	}
	return out
}

func dirOf(path string) string {
	i := strings.LastIndexByte(path, '/')
	if i <= 0 {
		return "/"
	}
	return path[:i]
}

func statUID(st os.FileInfo) uint64 {
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		return uint64(sys.Uid)
	}
	return 0
}

// peerUID extracts the SO_PEERCRED uid of a Unix connection.
func peerUID(conn net.Conn) (int, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return -1, errors.New("tclaunch: non-unix peer")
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
		return -1, errors.New("tclaunch: no peer credential")
	}
	return int(credential.Uid), nil
}
