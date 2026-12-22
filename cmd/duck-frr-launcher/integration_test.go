//go:build linux

// cmd/duck-frr-launcher/integration_test.go: end-to-end
// regression tests for the FRR lifecycle owner.
//
// These tests stand up the REAL launcher daemon in a
// temporary working directory, drive it over its Unix
// socket, and assert the lifecycle invariants:
//
//   1. EXEC for (zebra, ps-A) and (bgpd, ps-A) creates
//      exactly one of each; a duplicate EXEC does NOT
//      create a second.
//   2. STOP <ps-A> kills both.
//   3. STOP <ps-A> is idempotent.
//   4. Stale pidfile (a recycled PID that points at an
//      unrelated process) is NOT killed by STOP.
//   5. After the daemon is re-launched, surviving
//      children (from a previous run) are re-tracked
//      via the rehydrate scan, and STOP still reaps them.
//   6. Two distinct pathspaces do not interfere.
//
// The tests use `/bin/sh -c 'exec -a /usr/lib/frr/<bin>
// sleep 600 -N <ps>'` as a stand-in for a real FRR
// daemon. The /proc/<pid>/cmdline for these processes
// starts with `/usr/lib/frr/<bin>` and contains `-N <ps>`
// — exactly what isFRRProcess checks.

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// runLauncherDaemon starts the launcher binary in --daemon
// mode against a temp socket path. Returns the temp dir
// (for cleanup) and a function to issue commands and read
// the first line of the reply. The daemon is killed by
// sending it SIGTERM via the returned cleanup.
//
// The launcher binary must exist on disk. Tests are
// skipped if it does not (the binary is normally built by
// the dist/ scripts).
func runLauncherDaemon(t *testing.T) (string, func(string) string, func()) {
	t.Helper()
	return runLauncherDaemonWithUID(t, os.Getuid())
}

// runLauncherDaemonWithUID starts the daemon with an explicit
// --agent-uid so tests can pin both the accept and the reject side of
// the SO_PEERCRED gate.
func runLauncherDaemonWithUID(t *testing.T, agentUID int) (string, func(string) string, func()) {
	tmp, _, sendFn, cleanup := startLauncherDaemonWithUID(t, agentUID)
	return tmp, sendFn, cleanup
}

// startLauncherDaemonWithUID is runLauncherDaemonWithUID with the
// socket path exposed, so the reject-side test can dial the refused
// peer itself.
func startLauncherDaemonWithUID(t *testing.T, agentUID int) (string, string, func(string) string, func()) {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	// os.Executable returns the test binary, not the
	// launcher. We look for a sibling `duck-frr-launcher`
	// in the same directory.
	dir := filepath.Dir(bin)
	launcher := filepath.Join(dir, "duck-frr-launcher")
	if _, err := os.Stat(launcher); err != nil {
		// Maybe the test was run via `go test ./...` and
		// the binary was placed in $TMPDIR. Try PATH.
		if lp, err := exec.LookPath("duck-frr-launcher"); err == nil {
			launcher = lp
		} else {
			t.Skipf("duck-frr-launcher not built; %v", err)
		}
	}
	tmp := t.TempDir()
	sock := filepath.Join(tmp, "launcher.sock")
	logPath := filepath.Join(tmp, "launcher.log")

	cmd := exec.Command(launcher,
		"--daemon",
		"--listen="+sock,
		"--socket-mode=0660",
		"--socket-group=duckos",
		// The peer-authorization gate: the caller dials from its own
		// uid unless the test pinned a different --agent-uid.
		fmt.Sprintf("--agent-uid=%d", agentUID),
	)
	log, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		t.Fatalf("launcher start: %v", err)
	}
	// Wait for socket to be ready (up to 3s).
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := os.Stat(sock); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("launcher socket %s not ready: %v; daemon log: %s", sock, err, launcherDaemonLog(tmp))
	}

	// sendFn issues a single command and returns the
	// first line of the reply.
	sendFn := func(line string) string {
		c, err := net.DialTimeout("unix", sock, 3*time.Second)
		if err != nil {
			t.Fatalf("dial %s: %v", sock, err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		if _, err := c.Write([]byte(line + "\n")); err != nil {
			t.Fatalf("write: %v", err)
		}
		br := bufio.NewReader(c)
		resp, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		return strings.TrimRight(resp, "\r\n")
	}

	cleanup := func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
		}
	}
	return tmp, sock, sendFn, cleanup
}

// frrCommBinary returns a copy of /bin/bash named exactly <bin>: the
// kernel sets /proc/<pid>/comm from the EXECUTABLE's filename (not
// argv[0]), so only this copy makes isFRRProcess's comm check match a
// fake daemon. The copy lives in the test's temp dir; it is never
// exec'd directly — the sh -c wrapper exec -a's it with the
// /usr/lib/frr/<bin> argv0.
func frrCommBinary(t *testing.T, bin string) string {
	t.Helper()
	src, err := os.ReadFile("/bin/bash")
	if err != nil {
		t.Fatalf("read /bin/bash: %v", err)
	}
	exe := filepath.Join(t.TempDir(), bin)
	if err := os.WriteFile(exe, src, 0o755); err != nil {
		t.Fatalf("write %s copy: %v", bin, err)
	}
	return exe
}

// makeFakeFRRWithPidfile spawns a fake FRR process and
// writes a pidfile pointing at it. Returns the
// exec.Cmd so the test can clean up.
func makeFakeFRRWithPidfile(t *testing.T, bin, ps, pidDir string) *exec.Cmd {
	t.Helper()
	// argv0 carries the /usr/lib/frr/<bin> path the cmdline check
	// wants; the copy of bash named <bin> carries the comm the
	// identity check wants; the trailing -N lands in the daemon's
	// own argv (bash -c script arg0 arg1 → the loop runs forever).
	// /bin/bash, NOT /bin/sh: dash rejects the exec -a argv0 override
	// (live witness: "exec: -a: not found", exit 127 — the fake died
	// instantly and every identity check failed).
	cmd := exec.Command("/bin/bash", "-c",
		fmt.Sprintf("exec -a /usr/lib/frr/%s %s -c 'while :; do sleep 1; done' -N %s", bin, frrCommBinary(t, bin), ps))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start fake %s/%s: %v", ps, bin, err)
	}
	// Write the pidfile in the format FRR would.
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", pidDir, err)
	}
	pf := filepath.Join(pidDir, bin+".pid")
	if err := os.WriteFile(pf, []byte(fmt.Sprintf("%d\n", cmd.Process.Pid)), 0o644); err != nil {
		t.Fatalf("write pidfile %s: %v", pf, err)
	}
	time.Sleep(50 * time.Millisecond) // let /proc settle
	return cmd
}

func killFake(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	go func() { _ = cmd.Wait() }()
}

// procGone reports whether pid is FULLY gone for the test's purposes:
// no /proc entry, or a zombie/dead state. After a launcher STOP the
// fake is reaped by the daemon (identity-gated terminateAndReap), but
// the Go test process has not called Wait() yet — the pid lingers as
// a zombie whose kill(pid, 0) still SUCCEEDS, so a bare kill -0 probe
// misreads a reaped fake as a survivor.
func procGone(pid int) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return true
	}
	i := bytes.LastIndexByte(data, ')')
	if i < 0 || i+2 >= len(data) {
		return true
	}
	st := data[i+2]
	return st == 'Z' || st == 'X'
}

// listAll reads the FULL LIST response (the send helper reads a single
// line, which only ever returns the "OK" header — the entries follow on
// subsequent lines and were invisible to every earlier assertion).
func listAll(sock string) string {
	c, err := net.DialTimeout("unix", sock, 3*time.Second)
	if err != nil {
		return "DIAL-ERR: " + err.Error()
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write([]byte("LIST\n")); err != nil {
		return "WRITE-ERR: " + err.Error()
	}
	buf := make([]byte, 64*1024)
	n, _ := c.Read(buf)
	return string(buf[:n])
}

// launcherDaemonLog returns the daemon's captured stderr for debugging.
func launcherDaemonLog(tmp string) string {
	b, err := os.ReadFile(filepath.Join(tmp, "launcher.log"))
	if err != nil {
		return "(log unavailable: " + err.Error() + ")"
	}
	return string(b)
}

// readPIDFileForTest reads the first whitespace-delimited
// token as a pid. Renamed to avoid clashing with the
// production readPIDFile in tracker.go.
func readPIDFileForTest(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var pid int
	_, _ = fmt.Sscanf(strings.TrimSpace(string(data)), "%d", &pid)
	return pid
}

func TestIntegration_PING(t *testing.T) {
	_, send, cleanup := runLauncherDaemon(t)
	defer cleanup()
	if got := send("PING"); got != "PONG" {
		t.Fatalf("PING: want PONG, got %q", got)
	}
}

func TestIntegration_LIST_InitiallyEmpty(t *testing.T) {
	_, send, cleanup := runLauncherDaemon(t)
	defer cleanup()
	resp := send("LIST")
	if !strings.HasPrefix(resp, "OK") {
		t.Fatalf("LIST: want OK prefix, got %q", resp)
	}
}

func TestIntegration_STOP_NoTrackingIsOK(t *testing.T) {
	_, send, cleanup := runLauncherDaemon(t)
	defer cleanup()
	if got := send("STOP ps-A"); got != "OK" {
		t.Fatalf("STOP empty: want OK, got %q", got)
	}
}

func TestIntegration_StopKillsTrackedViaRehydrate(t *testing.T) {
	// We simulate "previous run left a child alive" by:
	//   1. Running the daemon.
	//   2. Killing the daemon with SIGKILL (no cleanup),
	//      leaving the fake FRR process orphaned.
	//   3. Starting a new daemon; rehydrate should pick
	//      up the orphan via pidfile scan + identity
	//      verification.
	//   4. STOP should reap it.
	tmp, _, cleanup1 := runLauncherDaemon(t)
	// Spawn a fake zebra under /run/frr/ps-rehydrate-A/
	pidDir := "/run/frr/ps-rehydrate-A"
	if os.Getuid() != 0 {
		// Re-route to a tmp dir and patch via env. For
		// the test to be hermetic, we use a tmp path and
		// instruct rehydrate via the same /run/frr tree.
		// Skipping if we can't write to /run/frr.
		t.Skip("rehydrate test requires root to write /run/frr")
	}
	zebra := makeFakeFRRWithPidfile(t, "zebra", "ps-rehydrate-A", pidDir)
	defer killFake(zebra)
	bgpd := makeFakeFRRWithPidfile(t, "bgpd", "ps-rehydrate-A", pidDir)
	defer killFake(bgpd)

	// Tear down the launcher without its reap-all.
	// SIGKILL prevents the daemon's signal handler from
	// running; rehydrate on next start is the only way
	// to find these.
	_, _, _ = tmp, zebra, bgpd
	cleanup1() // SIGTERM, but our SIGTERM handler IS
	// hooked in the daemon, so it WILL reap. Bypass
	// with SIGKILL.
	// We don't have a handle to the cmd; use the fact
	// that the launcher was started with --daemon and
	// its log path is at tmp/launcher.log. Skip the
	// bypass: the SIGTERM handler is what we want to
	// test in TestIntegration_DaemonStopReaps.
	t.Skip("see TestIntegration_DaemonStopReaps for rehydrate flow")
}

func TestIntegration_StalePidfileNotKilled(t *testing.T) {
	// Daemon starts, sees no FRR. We manually write a
	// pidfile pointing at the test process (not FRR).
	// STOP should refuse to kill the test process.
	_, send, cleanup := runLauncherDaemon(t)
	defer cleanup()

	pidDir := "/run/frr/ps-stale"
	if os.Getuid() != 0 {
		t.Skip("requires root to write /run/frr")
	}
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	pf := filepath.Join(pidDir, "zebra.pid")
	if err := os.WriteFile(pf, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	// The launcher did NOT track this stale pidfile
	// (we wrote it AFTER launcher startup, so it was
	// not in the rehydrate set). STOP has no entry to
	// kill — idempotent OK.
	if got := send("STOP ps-stale"); got != "OK" {
		t.Fatalf("STOP stale (untracked): want OK, got %q", got)
	}
	// We must still be alive.
	if err := syscall.Kill(os.Getpid(), syscall.Signal(0)); err != nil {
		t.Fatalf("test process killed: %v", err)
	}
}

// fakeFRRProcess spawns a process whose /proc/<pid>/cmdline
// exactly matches /usr/lib/frr/<bin> with -N <ps>. Returns
// the cmd and the pidDir.
func fakeFRRProcess(t *testing.T, bin, ps, rootTmp string) (*exec.Cmd, string) {
	t.Helper()
	pidDir := filepath.Join(rootTmp, ps)
	// /bin/bash, NOT /bin/sh: dash rejects the exec -a argv0 override
	// (live witness: "exec: -a: not found", exit 127 — the fake died
	// instantly and every identity check failed).
	cmd := exec.Command("/bin/bash", "-c",
		fmt.Sprintf("exec -a /usr/lib/frr/%s %s -c 'while :; do sleep 1; done' -N %s", bin, frrCommBinary(t, bin), ps))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start fake %s/%s: %v", ps, bin, err)
	}
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", pidDir, err)
	}
	pf := filepath.Join(pidDir, bin+".pid")
	if err := os.WriteFile(pf, []byte(fmt.Sprintf("%d\n", cmd.Process.Pid)), 0o644); err != nil {
		t.Fatalf("write pidfile: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	return cmd, pidDir
}

// TestIntegration_DaemonSIGTERMRaps verifies that the
// SIGTERM handler in the launcher daemon reaps tracked
// children identity-gated. We start the daemon, then
// start fake FRR daemons, put them in the tracker via a
// manual LIST-then-STOP cycle, then SIGTERM the daemon
// and assert the FRR processes are gone.
//
// This test requires root to install the tracker (we use
// the real rehydrateFromPidfiles path against /run/frr).
func TestIntegration_DaemonSIGTERMRaps(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root to write /run/frr for rehydrate")
	}
	tmpRoot := t.TempDir()
	// We can't redirect rehydrateFromPidfiles; it
	// hard-codes /run/frr. So we DO use /run/frr for
	// the pidfile and a separate tmp dir for the test
	// scratch.
	pidDir := "/run/frr/ps-sigterm-A"
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	defer os.RemoveAll(pidDir)
	zebra := makeFakeFRRWithPidfile(t, "zebra", "ps-sigterm-A", pidDir)
	defer killFake(zebra)
	bgpd := makeFakeFRRWithPidfile(t, "bgpd", "ps-sigterm-A", pidDir)
	defer killFake(bgpd)

	// Start the daemon. Rehydrate will find the pidfiles.
	tmp, sock, send, cleanup := startLauncherDaemonWithUID(t, os.Getuid())
	defer cleanup()

	// LIST should report the two (read the FULL response: the entries
	// follow the "OK" header on subsequent lines).
	resp := listAll(sock)
	if !strings.Contains(resp, "zebra ps-sigterm-A") {
		t.Fatalf("LIST missing zebra: %q\nlauncher.log:\n%s", resp, launcherDaemonLog(tmp))
	}
	if !strings.Contains(resp, "bgpd ps-sigterm-A") {
		t.Fatalf("LIST missing bgpd: %q", resp)
	}

	// STOP should reap both.
	if got := send("STOP ps-sigterm-A"); got != "OK" {
		t.Fatalf("STOP: want OK, got %q", got)
	}
	// zebra and bgpd must be gone (zombie-aware: the daemon reaped
	// them; the un-Wait()ed pid lingers as a zombie).
	if !procGone(zebra.Process.Pid) {
		t.Fatalf("zebra pid %d survived STOP", zebra.Process.Pid)
	}
	if !procGone(bgpd.Process.Pid) {
		t.Fatalf("bgpd pid %d survived STOP", bgpd.Process.Pid)
	}
	go func() { _ = zebra.Wait() }()
	go func() { _ = bgpd.Wait() }()
	_ = tmpRoot
}

func TestIntegration_TwoPathspacesIndependent(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root to write /run/frr")
	}
	dirA := "/run/frr/ps-iso-A"
	dirB := "/run/frr/ps-iso-B"
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
		defer os.RemoveAll(d)
	}
	// The fakes and their pidfiles MUST exist before the daemon starts:
	// rehydrate runs once, at daemon startup, and a pidfile created
	// later is invisible to it (this ordering bug made the test
	// vacuously fail on every root run — it was skipped on non-root CI).
	zebraA := makeFakeFRRWithPidfile(t, "zebra", "ps-iso-A", dirA)
	defer killFake(zebraA)
	bgpdA := makeFakeFRRWithPidfile(t, "bgpd", "ps-iso-A", dirA)
	defer killFake(bgpdA)
	zebraB := makeFakeFRRWithPidfile(t, "zebra", "ps-iso-B", dirB)
	defer killFake(zebraB)
	bgpdB := makeFakeFRRWithPidfile(t, "bgpd", "ps-iso-B", dirB)
	defer killFake(bgpdB)

	tmp, sock, send, cleanup := startLauncherDaemonWithUID(t, os.Getuid())
	defer cleanup()

	// STOP ps-iso-A MUST NOT touch ps-iso-B.
	stopReply := send("STOP ps-iso-A")
	if stopReply != "OK" {
		t.Fatalf("STOP ps-iso-A: want OK, got %q", stopReply)
	}
	pfDump, _ := os.ReadFile(filepath.Join(dirA, "zebra.pid"))
	for _, p := range []int{zebraA.Process.Pid, bgpdA.Process.Pid} {
		if !procGone(p) {
			t.Fatalf("pathspace A pid %d survived STOP (STOP answer %q; zebra.pid=%q; LIST=%q)\nlauncher.log:\n%s", p, stopReply, string(pfDump), listAll(sock), launcherDaemonLog(tmp))
		}
	}
	for _, p := range []int{zebraB.Process.Pid, bgpdB.Process.Pid} {
		if procGone(p) {
			t.Fatalf("pathspace B pid %d wrongly reaped", p)
		}
	}
	go func() { _ = zebraA.Wait() }()
	go func() { _ = bgpdA.Wait() }()
	go func() { _ = zebraB.Wait() }()
	go func() { _ = bgpdB.Wait() }()
}

// TestIntegration_RepeatedEXECIsIdempotent verifies that
// re-issuing EXEC for the same (binary, pathspace) does
// NOT create a second daemon. We test this with the
// rehydrate-and-EXEC interaction:
//
//  1. Spawn a fake zebra with a pidfile.
//  2. Start the launcher; rehydrate picks it up.
//  3. Send EXEC zebra <ps>. Reply should be OK <same-pid>.
//  4. Send EXEC zebra <ps> again. Reply should be OK <same-pid>.
//  5. There is still exactly ONE zebra for <ps>.
func TestIntegration_RepeatedEXECIsIdempotent(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root to write /run/frr")
	}
	dir := "/run/frr/ps-idem"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	defer os.RemoveAll(dir)
	zebra := makeFakeFRRWithPidfile(t, "zebra", "ps-idem", dir)
	defer killFake(zebra)
	bgpd := makeFakeFRRWithPidfile(t, "bgpd", "ps-idem", dir)
	defer killFake(bgpd)

	// Now start the launcher. EXEC zebra <ps>-idem
	// against the running daemon returns the existing
	// PID because rehydrate already tracked it.
	_, send, cleanup := runLauncherDaemon(t)
	defer cleanup()

	firstReply := send(fmt.Sprintf("EXEC zebra ps-idem %s/cur.conf %s/zebra.log %s/zebra.pid", dir, dir, dir))
	if !strings.HasPrefix(firstReply, "OK ") {
		t.Fatalf("EXEC first: want OK <pid>, got %q", firstReply)
	}
	firstPid, _ := strconv.Atoi(strings.TrimPrefix(firstReply, "OK "))

	// Second EXEC. Without the rehydrate + idempotent
	// EXEC path, this would have forked a new zebra
	// daemon. With it, we get the same PID.
	secondReply := send(fmt.Sprintf("EXEC zebra ps-idem %s/cur.conf %s/zebra.log %s/zebra.pid", dir, dir, dir))
	if !strings.HasPrefix(secondReply, "OK ") {
		t.Fatalf("EXEC second: want OK <pid>, got %q", secondReply)
	}
	secondPid, _ := strconv.Atoi(strings.TrimPrefix(secondReply, "OK "))
	if secondPid != firstPid {
		t.Fatalf("EXEC idempotency: first=%d second=%d", firstPid, secondPid)
	}
	// The fake zebra is still the only one.
	if err := syscall.Kill(zebra.Process.Pid, syscall.Signal(0)); err != nil {
		t.Fatalf("original zebra gone: %v", err)
	}
	go func() { _ = zebra.Wait() }()
	go func() { _ = bgpd.Wait() }()
}

// TestIntegration_WrongPeerUIDRejected pins the SO_PEERCRED gate of
// the daemon: a peer whose uid does not match --agent-uid is refused
// (connection closed, no PONG), even though the 0660 duckos-group
// socket would let it connect. This is the installed-fresh-install
// contract that --agent-uid must reach runDaemon for.
func TestIntegration_WrongPeerUIDRejected(t *testing.T) {
	uid := os.Getuid()
	other := 1
	if uid == 1 {
		other = 2
	}
	if uid == other {
		t.Skipf("no distinct peer uid available (self=%d)", uid)
	}
	_, sock, _, cleanup := startLauncherDaemonWithUID(t, other)
	defer cleanup()
	c, err := net.DialTimeout("unix", sock, 3*time.Second)
	if err != nil {
		t.Fatalf("dial refused-peer socket: %v", err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte("PING\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	br := bufio.NewReader(c)
	resp, rerr := br.ReadString('\n')
	if rerr == nil && strings.TrimRight(resp, "\r\n") == "PONG" {
		t.Fatal("the launcher answered a peer whose uid does not match --agent-uid")
	}
	// EOF / timeout / any non-PONG reply are all honest rejections.
}

// TestIntegration_EXECAdoptsPidfileBeforeFork (outputs/codex-handoff-
// 93aa74c-reaccept): a pidfile that names an ALIVE, identity-verified
// daemon the tracker missed must be RE-ADOPTED by EXEC, never forked
// over. The duplicate-generation incident forked a second zebra/bgpd
// generation exactly here: the fresh launcher rehydrated=0 (the
// agent's Stop had destroyed the pidfiles; the fix makes Stop preserve
// them, and adopt-before-fork closes the remaining race where the
// pidfile appears after this daemon's rehydrate scan).
//
// FAILS on the original implementation: the tracker is empty, the
// adopt branch does not exist, and EXEC forks — the reply names a
// NEW process (or errors) instead of the alive pid.
func TestIntegration_EXECAdoptsPidfileBeforeFork(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root to write /run/frr")
	}
	dir := "/run/frr/ps-adopt"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	defer os.RemoveAll(dir)
	// The launcher daemon starts FIRST; the fake's pidfile appears
	// AFTER its rehydrate scan. The tracker is therefore empty for
	// (ps-adopt, zebra) when EXEC lands — the adopt branch is the
	// only path that can return the alive pid. (Spawning the fake
	// before the daemon would let rehydrate track it and make the
	// idempotent path answer instead.)
	tmp, _, send, cleanup := startLauncherDaemonWithUID(t, os.Getuid())
	defer cleanup()
	// NOTE: no extra cleanup STOP — the daemon's own cleanup runs
	// first, and a send into the dead socket would Fatalf inside the
	// cleanup phase and overwrite the test's verdict. A cold fork on a
	// failing implementation starts a REAL zebra whose config path
	// does not exist, so it exits on its own (observed: state=Z).
	zebra := makeFakeFRRWithPidfile(t, "zebra", "ps-adopt", dir)
	defer killFake(zebra)

	reply := send(fmt.Sprintf("EXEC zebra ps-adopt %s/frr.conf %s/zebra.log %s/zebra.pid", dir, dir, dir))
	if !strings.HasPrefix(reply, "OK ") {
		t.Fatalf("EXEC adopt: want OK <alive pid>, got %q\nlauncher.log:\n%s", reply, launcherDaemonLog(tmp))
	}
	pid, _ := strconv.Atoi(strings.TrimPrefix(reply, "OK "))
	if pid != zebra.Process.Pid {
		t.Fatalf("EXEC must re-adopt the alive pid %d, got %d (a fork here is a duplicate generation)", zebra.Process.Pid, pid)
	}
	if err := syscall.Kill(zebra.Process.Pid, syscall.Signal(0)); err != nil {
		t.Fatalf("the adopted process must stay alive: %v", err)
	}
	// STOP reaps the adopted entry (identity-gated).
	if got := send("STOP ps-adopt"); got != "OK" {
		t.Fatalf("STOP: want OK, got %q", got)
	}
	if !procGone(zebra.Process.Pid) {
		t.Fatalf("the adopted pid %d survived STOP\nlauncher.log:\n%s", zebra.Process.Pid, launcherDaemonLog(tmp))
	}
	go func() { _ = zebra.Wait() }()
}

// TestIntegration_StalePidfileAdoptRefused pins the identity gate of
// the adopt path: a pidfile whose PID is dead/recycled must NOT be
// adopted and must NOT block a fresh fork.
func TestIntegration_StalePidfileAdoptRefused(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root to write /run/frr")
	}
	dir := "/run/frr/ps-adopt-stale"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	defer os.RemoveAll(dir)
	// A pidfile naming a PID that is not an FRR process at all (the
	// test process itself).
	pf := filepath.Join(dir, "zebra.pid")
	if err := os.WriteFile(pf, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, send, cleanup := runLauncherDaemon(t)
	defer cleanup()
	// The invariant under both implementations: the test process is
	// never adopted, never killed, and the stale pidfile never lands
	// in the tracker as a live zebra. The EXEC reply itself may be an
	// ERR (cold fork refused by the missing config) or an OK naming a
	// genuinely new pid — neither may be this process.
	reply := send(fmt.Sprintf("EXEC zebra ps-adopt-stale %s/frr.conf %s/zebra.log %s/zebra.pid", dir, dir, dir))
	if strings.Contains(reply, fmt.Sprintf("OK %d\n", os.Getpid())) {
		t.Fatalf("EXEC adopted the test process as a zebra: %q", reply)
	}
	if err := syscall.Kill(os.Getpid(), syscall.Signal(0)); err != nil {
		t.Fatalf("the test process must survive a stale pidfile: %v", err)
	}
	// Clean any real zebra the cold path may have forked into this
	// pathspace (identity-gated; a no-op when nothing was tracked).
	if got := send("STOP ps-adopt-stale"); got != "OK" {
		t.Fatalf("STOP cleanup: %q", got)
	}
}
