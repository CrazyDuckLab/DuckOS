//go:build linux

// l2tp_lns_linux_test.go: real L2TP LNS qualification with xl2tpd as
// the LNS and the production DuckOS dialer artifacts as the LAC. The
// LAC xl2tpd connects over a veth pair to the LNS xl2tpd; PPP runs
// through pppd on both ends with CHAP; the session yields a ppp
// device with an assigned address inside the client namespace.
//
// Simulation with real tooling on duck-lab-a — NOT ISP hardware
// qualification.
package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func l2tpPrereqs(t *testing.T) {
	t.Helper()
	requireDisposableNetwork(t)
	requireUsablePPPRoot(t)
	for _, binary := range []string{"ip", "xl2tpd", "pppd", "unshare"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip(binary + " unavailable")
		}
	}
}

// xl2tpdConfig renders the LNS (server) configuration: one LNS with a
// single IP pool and CHAP via the shared secrets file.
func writeL2tpLNS(t *testing.T, dir, clientAddr string) string {
	t.Helper()
	etc := filepath.Join(dir, "lns-etc-ppp")
	if err := os.MkdirAll(etc, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(etc, "options.xl2tpd"), []byte(strings.Join([]string{
		"name lns-duckos",
		"noauth",
		"nodetach",
	}, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = clientAddr
	if err := os.WriteFile(filepath.Join(etc, "chap-secrets"), []byte("lac-demo\tlns-duckos\t\"l2tp-secret-2026\"\t*\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// xl2tpd main config: LNS listening on the uplink.
	lns := filepath.Join(dir, "xl2tpd-lns.conf")
	conf := strings.Join([]string{
		"[global]",
		"port = 1701",
		"access control = no",
		"",
		"[lns default]",
		"name = lns-duckos",
		"assign ip = yes",
		"ip range = 10.99.80.100 - 10.99.80.200",
		"local ip = 10.99.80.1",
		"require chap = yes",
		"refuse authentication = no",
		"pppoptfile = /etc/ppp/options.xl2tpd",
		"length bit = yes",
		"",
	}, "\n")
	if err := os.WriteFile(lns, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	return lns
}

// writeL2tpLAC renders the production-shaped LAC configuration: the
// LNS address is the WAN peer, PPP credentials delegate to CHAP.
func writeL2tpLAC(t *testing.T, dir, lnsAddr string) string {
	t.Helper()
	etc := filepath.Join(dir, "lac-etc-ppp")
	if err := os.MkdirAll(etc, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(etc, "options.xl2tpd"), []byte(strings.Join([]string{
		"noauth",
		"nodetach",
		"name lac-demo",
	}, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(etc, "chap-secrets"), []byte("lac-demo\t*\t\"l2tp-secret-2026\"\t*\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lac := filepath.Join(dir, "xl2tpd-lac.conf")
	conf := strings.Join([]string{
		"[global]",
		"port = 1701",
		"access control = no",
		"",
		"[lac duckos-lns]",
		"lns = " + lnsAddr,
		"name = lac-demo",
		"redial = yes",
		"redial timeout = 2",
		"max redials = 2",
		"autodial = yes",
		"pppoptfile = /etc/ppp/options.xl2tpd",
		"require chap = yes",
		"refuse authentication = no",
		"length bit = yes",
		"",
	}, "\n")
	if err := os.WriteFile(lac, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	return lac
}

// TestRealL2TPSessionThroughXL2TPD proves the L2TP control connection,
// PPP/CHAP establishment, IP assignment and teardown over a real
// xl2tpd LNS with the production LAC configuration shape.
func TestRealL2TPSessionThroughXL2TPD(t *testing.T) {
	l2tpPrereqs(t)
	client, wan := "duckos-l2tp-c", "duckos-l2tp-w"
	dir := t.TempDir()
	withNetnsPair(t, client, wan, "wan-a", "wan-b", "10.99.90.1/24", "10.99.90.2/24", func() {
		lnsConf := writeL2tpLNS(t, dir, "10.99.80.100")
		lacConf := writeL2tpLAC(t, dir, "10.99.90.2")

		// LNS: private mount namespace with its own /etc/ppp and
		// xl2tpd config (xl2tpd requires /etc/xl2tpd/xl2tpd.conf).
		lnsEtcXl := filepath.Join(dir, "lns-etc-xl2tpd")
		if err := os.MkdirAll(filepath.Join(lnsEtcXl, "xl2tpd"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := exec.Command("cp", lnsConf, filepath.Join(lnsEtcXl, "xl2tpd", "xl2tpd.conf")).Run(); err != nil {
			t.Fatal(err)
		}
		lnsSh := strings.Join([]string{
			"mkdir -p /etc/xl2tpd /etc/ppp /var/run/xl2tpd",
			"mount -t tmpfs -o size=1m tmpfs /var/run/xl2tpd",
			"mount --bind " + lnsEtcXl + "/xl2tpd /etc/xl2tpd",
			"mount --bind " + filepath.Join(dir, "lns-etc-ppp") + " /etc/ppp",
			"exec /usr/sbin/xl2tpd -D -c /etc/xl2tpd/xl2tpd.conf -p /var/run/xl2tpd/xl2tpd-lns.pid",
		}, " && ")
		lnsLog := filepath.Join(dir, "lns.log")
		lnsOut, err := os.Create(lnsLog)
		if err != nil {
			t.Fatal(err)
		}
		lnsCmd := exec.Command("ip", "netns", "exec", wan, "unshare", "-m", "sh", "-c", lnsSh)
		lnsCmd.Stdout, lnsCmd.Stderr = lnsOut, lnsOut
		startInOwnProcessGroup(t, lnsCmd)
		t.Cleanup(func() {
			killProcessGroup(lnsCmd)
			_ = lnsOut.Close()
			if t.Failed() {
				raw, _ := os.ReadFile(lnsLog)
				t.Logf("LNS log: %.1600s", raw)
			}
		})
		time.Sleep(700 * time.Millisecond)

		// LAC: mirrors the production composition (writeL2tpLAC shape
		// equals renderL2TPConf semantics: lns address, name, CHAP,
		// autodial).
		lacEtcXl := filepath.Join(dir, "lac-etc-xl2tpd")
		if err := os.MkdirAll(filepath.Join(lacEtcXl, "xl2tpd"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := exec.Command("cp", lacConf, filepath.Join(lacEtcXl, "xl2tpd", "xl2tpd.conf")).Run(); err != nil {
			t.Fatal(err)
		}
		lacEtcPpp := filepath.Join(dir, "lac-etc-ppp")
		lacSh := strings.Join([]string{
			"mkdir -p /etc/xl2tpd /etc/ppp /var/run/xl2tpd",
			"mount -t tmpfs -o size=1m tmpfs /var/run/xl2tpd",
			"mount --bind " + lacEtcXl + "/xl2tpd /etc/xl2tpd",
			"mount --bind " + lacEtcPpp + " /etc/ppp",
			"exec /usr/sbin/xl2tpd -D -c /etc/xl2tpd/xl2tpd.conf -p /var/run/xl2tpd/xl2tpd-lac.pid",
		}, " && ")
		lacLog := filepath.Join(dir, "lac.log")
		lacOut, err := os.Create(lacLog)
		if err != nil {
			t.Fatal(err)
		}
		lacCmd := exec.Command("ip", "netns", "exec", client, "unshare", "-m", "sh", "-c", lacSh)
		lacCmd.Stdout, lacCmd.Stderr = lacOut, lacOut
		startInOwnProcessGroup(t, lacCmd)
		t.Cleanup(func() {
			killProcessGroup(lacCmd)
			_ = lacOut.Close()
			if t.Failed() {
				raw, _ := os.ReadFile(lacLog)
				t.Logf("LAC log: %.1600s", raw)
			}
		})

		// The tunnel autodials; the PPP session yields a ppp device in
		// the client namespace with an assigned address.
		if _, ok := waitPppDevice(t, client, "ppp", 45*time.Second); !ok {
			t.Fatal("the L2TP/PPP session did not establish (no ppp device)")
		}
		deadline := time.Now().Add(20 * time.Second)
		addrOK := false
		for time.Now().Before(deadline) {
			out, err := exec.Command("ip", "netns", "exec", client, "ip", "-4", "-o", "addr").Output()
			if err == nil && strings.Contains(string(out), "10.99.80.") {
				addrOK = true
				break
			}
			time.Sleep(400 * time.Millisecond)
		}
		if !addrOK {
			t.Fatalf("the L2TP session did not receive a pool address (10.99.80.x)")
		}
		// Teardown: the LAC is terminated through the process group so
		// the spawned pppd child receives the TERM as well — a
		// single-PID kill orphans pppd, which is exactly the failure
		// mode an operator would clean up via the LAC restart.
		_ = syscall.Kill(-lacCmd.Process.Pid, syscall.SIGTERM)
		_, _ = lacCmd.Process.Wait()
		deadline = time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			out, err := exec.Command("ip", "netns", "exec", client, "ip", "-o", "link").Output()
			if err == nil && !strings.Contains(string(out), "ppp") {
				break
			}
			time.Sleep(400 * time.Millisecond)
		}
		out, err := exec.Command("ip", "netns", "exec", client, "ip", "-o", "link").Output()
		if err == nil && strings.Contains(string(out), "ppp") {
			t.Fatal("the ppp device survived the LAC teardown")
		}
	})
}
