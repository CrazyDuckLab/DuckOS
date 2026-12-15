package agent

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/cellular"
)

// scriptableMM runs a scripted mmcli.
type scriptableMM struct {
	steps     [][]string
	responses map[string][]byte
	errs      map[string]error
}

func (s *scriptableMM) Run(_ context.Context, args ...string) ([]byte, error) {
	key := strings.Join(args, " ")
	s.steps = append(s.steps, args)
	if err, ok := s.errs[key]; ok {
		return nil, err
	}
	if out, ok := s.responses[key]; ok {
		return out, nil
	}
	return []byte{}, nil
}

const mmStatusReady = `
  ----------------
  System   |  device: /sys/devices/pci0000:00
           |    manufacturer: FakeCorp
  ----------------
  Status   |  state: connected
           |  power state: on
           |  access technologies: lte, 5gnr
           |  signal quality: 87% (recent)
           |  power save: disabled
  ----------------
  Modes    |  supported:
  ----------------
  SIM      |  /org/freedesktop/ModemManager1/SIM/0 (active)
           |    primary path: /org/freedesktop/ModemManager1/SIM/0
  Bearer   |  /org/freedesktop/ModemManager1/Bearer/0 (active)
           |    connected: yes
  Ports: cdc-wdm0 (qmi), wwan0 (net), ttyUSB0 (at)
`

const mmStatusRegistered = `
  Status   |  state: registered
           |  power state: on
  SIM      |  /org/freedesktop/ModemManager1/SIM/0 (active)
  Ports: cdc-wdm0 (qmi), wwan0 (net), ttyUSB0 (at)
`

const mmStatusPinLocked = `
  Status   |  state: enabled
           |  lock state: sim-pin2
  SIM      |  /org/freedesktop/ModemManager1/SIM/0 (active)
           |    sim identifier: 8901000
           |    state: blocked (pin required)
`

func modemInventoryJSON(idx string) []byte {
	return []byte(`{"modem-list":[{"dbus-path":"/org/freedesktop/ModemManager1/Modem/` + idx + `"}]}`)
}

const mmDetailJSON = `{"modem":{"manufacturer":"FakeCorp","model":"Fake5G","state":"connected","signal-quality":{"value":87}}}`

func planFixture(t *testing.T, dir string, auth cellular.AuthMode) {
	t.Helper()
	p, err := cellular.Build([]cellular.Profile{{
		ID: "main", Name: "Data", APN: "internet", IPType: cellular.IPv4v6,
		Auth: auth, Enabled: true,
		UserRef: `{"id":"cell-user","purpose":"cellular-apn"}`,
		PassRef: `{"id":"cell-pass","purpose":"cellular-apn"}`,
	}}, "main", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := cellular.SavePlan(dir, p); err != nil {
		t.Fatal(err)
	}
}

func TestStatusParsesHonestEvidence(t *testing.T) {
	mm := &scriptableMM{responses: map[string][]byte{
		"-m 0":             []byte(mmStatusReady),
		"-L --output-json": modemInventoryJSON("0"),
	}}
	c := &ModemControl{Dir: privateTestDir(t), Runner: mm, now: time.Now}
	st, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Supported || st.State != cellular.StateConnected || st.SignalPercent != 87 {
		t.Fatalf("status mismatch: %+v", st)
	}
	if st.Operator != "" || st.SIM.State != "ready" {
		t.Fatalf("sim/oper mismatch: %+v", st.SIM)
	}
	if st.Interface != "wwan0" {
		t.Fatalf("interface = %q, want wwan0", st.Interface)
	}
}

func TestPINLockedIsHonestUnsupported(t *testing.T) {
	mm := &scriptableMM{responses: map[string][]byte{
		"-m 0":             []byte(mmStatusPinLocked),
		"-L --output-json": modemInventoryJSON("0"),
	}}
	c := &ModemControl{Dir: privateTestDir(t), Runner: mm, now: time.Now}
	st, _ := c.Status(context.Background())
	if st.SIM.State != "pin-locked" || st.SIM.Reason == "" {
		t.Fatalf("pin lock must surface with a reason: %+v", st.SIM)
	}
	if strings.Contains(strings.ToLower(st.SIM.Reason), "pin=") {
		t.Fatal("reason must not carry secret material")
	}
}

func TestConnectIsSecretFreeArgv(t *testing.T) {
	dir := privateTestDir(t)
	planFixture(t, dir, cellular.AuthNone)
	mm := &scriptableMM{responses: map[string][]byte{
		"-L --output-json": modemInventoryJSON("0"),
		"-m 0 --simple-connect apn=internet,ip-type=ipv4v6,allow-roaming=false": []byte{},
		"-m 0": []byte(mmStatusReady),
	}}
	c := &ModemControl{Dir: dir, Runner: mm, now: time.Now}
	st, err := c.Connect(context.Background(), "main")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if st.State != cellular.StateConnected {
		t.Fatalf("state = %v", st.State)
	}
	for _, args := range mm.steps {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "pin=") || strings.Contains(joined, "password=") || strings.Contains(joined, "user=") {
			t.Fatalf("argv carries secret material: %q", joined)
		}
	}
}

func TestConnectRefusesCredentialProfilesBeforeExec(t *testing.T) {
	dir := privateTestDir(t)
	planFixture(t, dir, cellular.AuthCHAP)
	mm := &scriptableMM{}
	c := &ModemControl{Dir: dir, Runner: mm, now: time.Now}
	_, err := c.Connect(context.Background(), "main")
	// Without the D-Bus secret transport the refusal stays honest and
	// pre-exec.
	if err == nil || !strings.Contains(err.Error(), "not wired") {
		t.Fatalf("credential profile must be refused with the reason, got %v", err)
	}
	if len(mm.steps) != 0 {
		t.Fatal("refusal must happen before any mmcli exec")
	}
}

func TestConnectFailureRecordsBackoff(t *testing.T) {
	dir := privateTestDir(t)
	planFixture(t, dir, cellular.AuthNone)
	mm := &scriptableMM{
		responses: map[string][]byte{"-L --output-json": modemInventoryJSON("0"), "-m 0 --output-json": []byte(mmDetailJSON), "-m 0": []byte(mmStatusReady)},
		errs:      map[string]error{"-m 0 --simple-connect apn=internet,ip-type=ipv4v6,allow-roaming=false": errors.New("bearer setup failed")},
	}
	c := &ModemControl{Dir: dir, Runner: mm, now: time.Now}
	if _, err := c.Connect(context.Background(), "main"); err == nil {
		t.Fatal("expected failure")
	}
	c.mu.Lock()
	attempt := c.retryCount
	c.mu.Unlock()
	if attempt != 1 {
		t.Fatalf("retry counter = %d", attempt)
	}
}

func TestReconcilePlanCorruptFailsClosed(t *testing.T) {
	dir := privateTestDir(t)
	// Corrupt plan file.
	if err := writeFileHelper(dir+"/cellular-plan.json", []byte("{bad")); err != nil {
		t.Fatal(err)
	}
	c := &ModemControl{Dir: dir, Runner: &scriptableMM{}, now: time.Now}
	st, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("reconcile must not error on corrupt plan, it must report: %v", err)
	}
	if !strings.Contains(st.Reason, "corrupt") {
		t.Fatalf("reason = %q", st.Reason)
	}
}

func TestReconcileConnectsActiveProfile(t *testing.T) {
	dir := privateTestDir(t)
	planFixture(t, dir, cellular.AuthNone)
	// Stateful modem: registered before the connect, connected after.
	reads := 0
	var mu sync.Mutex
	mm := &scriptableMM{responses: map[string][]byte{
		"-L --output-json":   modemInventoryJSON("0"),
		"-m 0 --output-json": []byte(mmDetailJSON),
	}}
	mm.errs = map[string]error{}
	mm.responses["-m 0"] = nil
	// Wrap: the scriptableMM cannot express sequences, so drive the
	// connect through a runner that flips the fixture on the
	// --simple-connect command.
	runner := runnerFunc(func(ctx context.Context, args ...string) ([]byte, error) {
		key := strings.Join(args, " ")
		if strings.Contains(key, "--simple-connect") {
			mu.Lock()
			connected = true
			mu.Unlock()
			return []byte{}, nil
		}
		if key == "-m 0" {
			mu.Lock()
			reads++
			done := connected
			mu.Unlock()
			if done {
				return []byte(mmStatusReady), nil
			}
			return []byte(mmStatusRegistered), nil
		}
		if out, ok := mm.responses[key]; ok && out != nil {
			return out, nil
		}
		return []byte{}, nil
	})
	c := &ModemControl{Dir: dir, Runner: runner, now: time.Now}
	st, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if st.State != cellular.StateConnected {
		t.Fatalf("state = %v", st.State)
	}
	if !connected {
		t.Fatal("reconcile must have issued the connect")
	}
}

// runnerFunc adapts a closure to ModemRunner.
type runnerFunc func(ctx context.Context, args ...string) ([]byte, error)

func (f runnerFunc) Run(ctx context.Context, args ...string) ([]byte, error) {
	return f(ctx, args...)
}

var (
	connectedMtx sync.Mutex
	connected    bool
)

func writeFileHelper(path string, data []byte) error {
	return os.WriteFile(path, data, 0600)
}
