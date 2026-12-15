//go:build linux

// frr/runtime_stop_test.go: the confirm-or-preserve contract of
// Runtime.Stop (outputs/codex-handoff-93aa74c-reaccept). The
// duplicate-generation incident: a combined systemd stop stopped the
// launcher first; the agent's launcherStop dial failed; the fallback
// sweep silently dropped EPERM from every kill(2) — the agent runs
// uid 0 with an EMPTY capability set and kill(2) requires the same
// uid or CAP_KILL, while the daemons run as uid=frr — and then Stop
// removed the pathspace pidfiles. A fresh launcher found
// rehydrated=0 and its EXEC forked a second zebra/bgpd generation
// (both bound :179; BGP went Idle).
//
// The tests run the PRODUCTION Stop() under the agent's exact
// credential (uid 0, every capability set empty) via a setpriv child
// and assert that survivors keep their pidfiles. They FAIL on the
// original implementation (the pidfiles were removed) — they are the
// native regression for the fix.
//
// Native execution: compiled and run on linux/amd64 as root with
// setpriv available (see FINAL-HANDOFF for the run locations). On
// macOS the whole file is excluded by the build tag.
package frr

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain doubles as the re-exec entry for the setpriv child: when
// DUCKOS_FRR_STOP_HELPER is set the binary runs the PRODUCTION
// Runtime.Stop() with a dead launcher socket and reports the outcome
// (pidfiles preserved or not) as KEY=VALUE lines, without running
// any test.
func TestMain(m *testing.M) {
	if os.Getenv("DUCKOS_FRR_STOP_HELPER") != "" {
		os.Exit(runStopHelperChild())
	}
	os.Exit(m.Run())
}

func atoiEnv(name string) int {
	v, _ := strconv.Atoi(os.Getenv(name))
	return v
}

func runStopHelperChild() int {
	sockDir := os.Getenv("DUCKOS_FRR_HELPER_SOCKDIR")
	pathspace := os.Getenv("DUCKOS_FRR_HELPER_PATHSPACE")
	if sockDir == "" || pathspace == "" {
		fmt.Println("HELPER_ERROR=missing env")
		return 3
	}
	r := &Runtime{
		pathspace: pathspace,
		sockDir:   sockDir,
		zebraPID:  atoiEnv("DUCKOS_FRR_HELPER_ZEBRA"),
		bgpdPID:   atoiEnv("DUCKOS_FRR_HELPER_BGPD"),
		clock:     time.Now,
	}
	// The launcher socket points at a path inside sockDir that the
	// test never creates: launcherStop MUST fail (the incident's
	// "dial ... no such file").
	prev := frrLauncherSocket
	frrLauncherSocket = func() string { return filepath.Join(sockDir, "no-launcher.sock") }
	r.Stop()
	frrLauncherSocket = prev
	_, statErr := os.Stat(filepath.Join(sockDir, "zebra.pid"))
	fmt.Printf("PRESERVED=%v\n", statErr == nil)
	return 0
}

// spawnUIDFrrFake spawns a long-lived process with the frr identity
// whose /proc/<pid>/cmdline matches /usr/lib/frr/<bin> -N <ps>. The
// frr uid is required: kill(2) from the zero-capability agent cred
// fails EPERM only across uids — a root-owned fake would be signalled
// even with empty caps (same-uid rule) and the incident would not
// reproduce.
func spawnUIDFrrFake(t *testing.T, bin, ps string) *exec.Cmd {
	t.Helper()
	if _, err := exec.LookPath("setpriv"); err != nil {
		t.Skipf("setpriv required: %v", err)
	}
	uid, gid, err := lookupFRRIDs()
	if err != nil {
		t.Skipf("no frr identity on this host: %v", err)
	}
	cmd := exec.Command("setpriv",
		"--reuid="+strconv.Itoa(uid), "--regid="+strconv.Itoa(gid),
		"--clear-groups", "/bin/bash", "-c",
		fmt.Sprintf("exec -a /usr/lib/frr/%s /bin/bash -c 'while :; do sleep 1; done' -N %s", bin, ps))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start fake %s/%s as uid=%d: %v", ps, bin, uid, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", cmd.Process.Pid)); err == nil &&
			strings.Contains(string(data), "-N "+ps) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cmd
}

func killTestProcess(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	go func() { _ = cmd.Wait() }()
}

func writePidfile(t *testing.T, dir, name string, pid int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".pid"), []byte(fmt.Sprintf("%d\n", pid)), 0o644); err != nil {
		t.Fatalf("write pidfile: %v", err)
	}
}

// runStopHelperAsAgentCred re-executes the test binary under the
// agent's exact credential and returns its stdout.
func runStopHelperAsAgentCred(t *testing.T, env map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("setpriv"); err != nil {
		t.Skipf("setpriv required: %v", err)
	}
	gid := os.Getgid()
	full := map[string]string{"DUCKOS_FRR_STOP_HELPER": "stop"}
	for k, v := range env {
		full[k] = v
	}
	args := []string{
		"--bounding-set=-all", "--inh-caps=-all", "--ambient-caps=-all",
		"--reuid=0", "--regid=" + strconv.Itoa(gid), "--clear-groups",
		os.Args[0],
		"-test.run=^$",
	}
	cmd := exec.Command("setpriv", args...)
	cmd.Env = os.Environ()
	for k, v := range full {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	if err != nil && !strings.Contains(string(out), "PRESERVED=") {
		t.Fatalf("helper child failed: %v\n%s", err, out)
	}
	return string(out)
}

// TestStopPreservesPidfilesWhenFallbackCannotSignal is the native
// regression for the incident: with the launcher unreachable and the
// agent's credential unable to signal the uid=frr daemons, Stop must
// PRESERVE the pidfiles (the fresh launcher re-adopts the survivors
// from them) instead of destroying them. FAILS on the original
// implementation (the pidfiles were removed).
func TestStopPreservesPidfilesWhenFallbackCannotSignal(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root")
	}
	ps := "ps-stop-keep"
	sockDir := filepath.Join(PathspaceBase, ps)
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	zebra := spawnUIDFrrFake(t, "zebra", ps)
	defer killTestProcess(t, zebra)
	bgpd := spawnUIDFrrFake(t, "bgpd", ps)
	defer killTestProcess(t, bgpd)
	writePidfile(t, sockDir, "zebra", zebra.Process.Pid)
	writePidfile(t, sockDir, "bgpd", bgpd.Process.Pid)

	out := runStopHelperAsAgentCred(t, map[string]string{
		"DUCKOS_FRR_HELPER_SOCKDIR":   sockDir,
		"DUCKOS_FRR_HELPER_PATHSPACE": ps,
		"DUCKOS_FRR_HELPER_ZEBRA":     strconv.Itoa(zebra.Process.Pid),
		"DUCKOS_FRR_HELPER_BGPD":      strconv.Itoa(bgpd.Process.Pid),
	})
	if !strings.Contains(out, "PRESERVED=true") {
		t.Fatalf("Stop destroyed the pidfiles while the daemons survived (duplicate-generation path); helper said:\n%s", out)
	}
	// The survivors are still alive and still identity-verified.
	if !isFRRForPathspace(zebra.Process.Pid, ps) || !isFRRForPathspace(bgpd.Process.Pid, ps) {
		t.Fatalf("the fake daemons must survive the unsignaled Stop (zebra/bgpd identity gone)")
	}
}

// TestStopPreservesPidfilesFoundInPidfiles covers the recorded-PID=0
// branch: even when the runtime's bookkeeping lost the PIDs, the
// pidfiles themselves are FRR's durable record — alive daemons named
// there must keep the pathspace. FAILS on the original
// implementation.
func TestStopPreservesPidfilesFoundInPidfiles(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root")
	}
	ps := "ps-stop-pf"
	sockDir := filepath.Join(PathspaceBase, ps)
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	zebra := spawnUIDFrrFake(t, "zebra", ps)
	defer killTestProcess(t, zebra)
	writePidfile(t, sockDir, "zebra", zebra.Process.Pid)

	out := runStopHelperAsAgentCred(t, map[string]string{
		"DUCKOS_FRR_HELPER_SOCKDIR":   sockDir,
		"DUCKOS_FRR_HELPER_PATHSPACE": ps,
		"DUCKOS_FRR_HELPER_ZEBRA":     "0",
		"DUCKOS_FRR_HELPER_BGPD":      "0",
	})
	if !strings.Contains(out, "PRESERVED=true") {
		t.Fatalf("Stop ignored the alive daemon named by the pidfile; helper said:\n%s", out)
	}
	if !isFRRForPathspace(zebra.Process.Pid, ps) {
		t.Fatalf("the fake daemon must survive")
	}
}

// TestStopCompletesWhenSignalsSucceed pins the other half of the
// contract: when termination CAN be confirmed (here: the test's own
// credential may signal the frr-uid fakes), Stop removes the
// pathspace — the full-shutdown semantics are unchanged. GREEN on the
// original implementation too (regression guard).
func TestStopCompletesWhenSignalsSucceed(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root")
	}
	ps := "ps-stop-full"
	sockDir := filepath.Join(PathspaceBase, ps)
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	zebra := spawnUIDFrrFake(t, "zebra", ps)
	defer killTestProcess(t, zebra)
	bgpd := spawnUIDFrrFake(t, "bgpd", ps)
	defer killTestProcess(t, bgpd)
	writePidfile(t, sockDir, "zebra", zebra.Process.Pid)
	writePidfile(t, sockDir, "bgpd", bgpd.Process.Pid)

	// The test process runs uid 0 with full capabilities: its kills
	// succeed, so Stop confirms termination and removes the dir.
	prev := frrLauncherSocket
	frrLauncherSocket = func() string { return filepath.Join(sockDir, "no-launcher.sock") }
	r := &Runtime{pathspace: ps, sockDir: sockDir, zebraPID: zebra.Process.Pid, bgpdPID: bgpd.Process.Pid, clock: time.Now}
	r.Stop()
	frrLauncherSocket = prev

	if _, err := os.Stat(sockDir); !os.IsNotExist(err) {
		t.Fatalf("Stop must remove the confirmed-dead pathspace, stat err=%v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !isFRRForPathspace(zebra.Process.Pid, ps) && !isFRRForPathspace(bgpd.Process.Pid, ps) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the daemons must be terminated by a permitted Stop")
}

// TestStopIsIdempotent pins the second Stop being a no-op.
func TestStopIsIdempotent(t *testing.T) {
	prev := frrLauncherSocket
	frrLauncherSocket = func() string { return "/nonexistent/duckos-frr-stop-idem.sock" }
	defer func() { frrLauncherSocket = prev }()
	r := &Runtime{
		pathspace: "ps-stop-idem",
		sockDir:   filepath.Join(t.TempDir(), "ps-stop-idem"),
		clock:     time.Now,
	}
	r.Stop()
	if !r.stopped {
		t.Fatalf("Stop must mark stopped")
	}
	r.Stop() // must not panic, must not redo work
}
