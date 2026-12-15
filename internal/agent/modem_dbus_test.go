package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/cellular"
	"github.com/CrazyDuckLab/DuckOS/internal/vault"
)

// fakeDBus records every secret transport call so tests can assert
// the exact arguments and that no secret leaked into any other
// channel.
type fakeDBus struct {
	mu       sync.Mutex
	pins     []string
	puks     [][2]string
	connects []simpleConnectCall
	errPIN   error
	errPUK   error
	errConn  error
}

type simpleConnectCall struct {
	ModemPath    string
	APN          string
	IPType       string
	AllowRoaming bool
	User         string
	Password     string
	Auth         string
}

func (f *fakeDBus) UnlockPIN(_ context.Context, simPath, pin string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pins = append(f.pins, simPath+"|"+pin)
	return f.errPIN
}

func (f *fakeDBus) UnlockPUK(_ context.Context, simPath, puk, newPin string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puks = append(f.puks, [2]string{simPath + "|" + puk, newPin})
	return f.errPUK
}

func (f *fakeDBus) SimpleConnect(_ context.Context, modemPath, apn, ipType string, allowRoaming bool, user, password, auth string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.connects = append(f.connects, simpleConnectCall{modemPath, apn, ipType, allowRoaming, user, password, auth})
	return f.errConn
}

// fakeCellularSecrets resolves canned references.
type fakeCellularSecrets struct {
	values map[string][]byte
}

func (f fakeCellularSecrets) Resolve(_ context.Context, ref vault.Reference) ([]byte, error) {
	v, ok := f.values[ref.ID]
	if !ok {
		return nil, errors.New("unknown reference")
	}
	return v, nil
}

const mmStatusReadySIM = `
  ----------------
  Status   |  state: registered
           |  power state: on
  ----------------
  SIM      |  /org/freedesktop/ModemManager1/SIM/0 (active)
           |    primary path: /org/freedesktop/ModemManager1/SIM/0
`

func dbusControl(mm ModemRunner, db ModemDBus, sec CellularSecretResolver) *ModemControl {
	return &ModemControl{Dir: "/nonexistent-cellular-test", Runner: mm, DBus: db, Secrets: sec, now: time.Now}
}

// TestUnlockPINTrafficGoesThroughDBus pins the PIN/PUK unlock chain:
// the SIM object path comes from the real modem status text and the
// secret is handed to the D-Bus transport only.
func TestUnlockPINTrafficGoesThroughDBus(t *testing.T) {
	mm := &scriptableMM{responses: map[string][]byte{
		"-m 0":             []byte(mmStatusReadySIM),
		"-L --output-json": modemInventoryJSON("0"),
	}}
	db := &fakeDBus{}
	c := dbusControl(mm, db, nil)

	if err := c.UnlockPIN(context.Background(), "4321"); err != nil {
		t.Fatalf("UnlockPIN: %v", err)
	}
	if len(db.pins) != 1 || !strings.Contains(db.pins[0], "/SIM/0|4321") {
		t.Fatalf("pins = %v", db.pins)
	}
	if err := c.UnlockPUK(context.Background(), "12345678", "9876"); err != nil {
		t.Fatalf("UnlockPUK: %v", err)
	}
	if len(db.puks) != 1 || !strings.Contains(db.puks[0][0], "12345678") || db.puks[0][1] != "9876" {
		t.Fatalf("puks = %v", db.puks)
	}
	// No mmcli invocation may carry the PIN: argv stays secret-free.
	for _, args := range mm.steps {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "4321") || strings.Contains(joined, "9876") {
			t.Fatalf("secret leaked into mmcli argv: %q", joined)
		}
	}
}

// TestUnlockPINWithoutDBusIsHonestAndSafe: without the D-Bus transport
// the unlock is refused with the honest reason and never touches mmcli.
func TestUnlockPINWithoutDBusIsHonestAndSafe(t *testing.T) {
	mm := &scriptableMM{responses: map[string][]byte{
		"-m 0":             []byte(mmStatusReadySIM),
		"-L --output-json": modemInventoryJSON("0"),
	}}
	c := dbusControl(mm, nil, nil)
	err := c.UnlockPIN(context.Background(), "4321")
	if err == nil || !strings.Contains(err.Error(), "not wired") {
		t.Fatalf("err = %v, want not-wired refusal", err)
	}
	if len(mm.steps) != 0 {
		t.Fatalf("mmcli must not run: %v", mm.steps)
	}
}

// TestUnlockPINErrorIsStatic: a SIM rejection surfaces as the
// transport's static secret-free reason.
func TestUnlockPINErrorIsStatic(t *testing.T) {
	mm := &scriptableMM{responses: map[string][]byte{
		"-m 0":             []byte(mmStatusReadySIM),
		"-L --output-json": modemInventoryJSON("0"),
	}}
	db := &fakeDBus{errPIN: errors.New("cellular: the SIM rejected the PIN (invalid)")}
	c := dbusControl(mm, db, nil)
	err := c.UnlockPIN(context.Background(), "9999")
	if err == nil || !strings.Contains(err.Error(), "rejected the PIN") {
		t.Fatalf("err = %v", err)
	}
}

// pap/chap connect: the profile validates only when DBus+Secrets are
// wired; credentials resolve through the vault seam and ride the D-Bus
// dict — never the mmcli argv.
func TestConnectPAPCHAPThroughDBus(t *testing.T) {
	dir := privateTestDir(t)
	planFixture(t, dir, cellular.AuthCHAP)
	mm := &scriptableMM{responses: map[string][]byte{
		"-m 0":             []byte(mmStatusReadySIM),
		"-L --output-json": modemInventoryJSON("0"),
	}}
	db := &fakeDBus{}
	c := dbusControl(mm, db, fakeCellularSecrets{values: map[string][]byte{
		"cell-user": []byte("ops@lab"),
		"cell-pass": []byte("s3cret!value"),
	}})
	c.Dir = dir

	st, err := c.ConnectTransaction(context.Background(), "main")
	if err != nil {
		t.Fatalf("ConnectTransaction: %v", err)
	}
	_ = st
	if len(db.connects) != 1 {
		t.Fatalf("connects = %d", len(db.connects))
	}
	call := db.connects[0]
	if call.ModemPath != "/org/freedesktop/ModemManager1/Modem/0" {
		t.Fatalf("modem path %q", call.ModemPath)
	}
	if call.User != "ops@lab" || call.Password != "s3cret!value" || call.Auth != "chap" {
		t.Fatalf("credentials wrong: %+v", call)
	}
	if call.APN != "internet" || call.IPType != "ipv4v6" {
		t.Fatalf("apn/ip-type wrong: %+v", call)
	}
	// No mmcli argv may carry credentials or the APN goes only through
	// the dict — the argv path must never see user/password.
	for _, args := range mm.steps {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "s3cret!value") || strings.Contains(joined, "ops@lab") {
			t.Fatalf("credential leaked into mmcli argv: %q", joined)
		}
	}
}

// Without the D-Bus transport the pap/chap refusal stays honest.
func TestConnectPAPCHAPWithoutDBusRefused(t *testing.T) {
	dir := privateTestDir(t)
	planFixture(t, dir, cellular.AuthPAP)
	mm := &scriptableMM{responses: map[string][]byte{
		"-m 0":             []byte(mmStatusReadySIM),
		"-L --output-json": modemInventoryJSON("0"),
	}}
	c := dbusControl(mm, nil, nil)
	c.Dir = dir
	_, err := c.ConnectTransaction(context.Background(), "main")
	if err == nil || !strings.Contains(err.Error(), "D-Bus secret transport, which is not wired") {
		t.Fatalf("err = %v", err)
	}
}

// A vault resolve failure must not reach the D-Bus transport and must
// not carry secret material in its reason.
func TestConnectPAPCHAPResolveFailureIsStatic(t *testing.T) {
	dir := privateTestDir(t)
	planFixture(t, dir, cellular.AuthPAP)
	mm := &scriptableMM{responses: map[string][]byte{
		"-m 0":             []byte(mmStatusReadySIM),
		"-L --output-json": modemInventoryJSON("0"),
	}}
	db := &fakeDBus{}
	c := dbusControl(mm, db, fakeCellularSecrets{values: map[string][]byte{}})
	c.Dir = dir
	_, err := c.ConnectTransaction(context.Background(), "main")
	if err == nil || !strings.Contains(err.Error(), "resolve username credential failed") {
		t.Fatalf("err = %v", err)
	}
	if len(db.connects) != 0 {
		t.Fatalf("D-Bus must not be called on resolve failure")
	}
}

// TestDBusProductionGuards pins the production MMDbus input guards:
// non-canonical object paths and malformed pins are refused before
// any bus traffic, and error classification stays secret-free.
func TestDBusProductionGuards(t *testing.T) {
	prod := MMDbus{}
	ctx := context.Background()
	if err := prod.UnlockPIN(ctx, "/org/freedesktop/ModemManager1/SIM/x", "1234"); err == nil {
		t.Fatal("non-canonical sim path must be refused")
	}
	if err := prod.UnlockPIN(ctx, "/org/freedesktop/ModemManager1/SIM/0", "12a4"); err == nil {
		t.Fatal("non-digit pin must be refused")
	}
	if err := prod.UnlockPUK(ctx, "/org/freedesktop/ModemManager1/SIM/0", "12a45", "1234"); err == nil {
		t.Fatal("non-digit puk must be refused")
	}
	if err := prod.SimpleConnect(ctx, "/org/freedesktop/ModemManager1/Modem/x", "internet", "ipv4", false, "", "", ""); err == nil {
		t.Fatal("non-canonical modem path must be refused")
	}
	if err := prod.SimpleConnect(ctx, "/org/freedesktop/ModemManager1/Modem/0", "internet", "ipv4", false, "u", "p", "bogus"); err == nil {
		t.Fatal("bogus auth must be refused")
	}
	if err := prod.SimpleConnect(ctx, "/org/freedesktop/ModemManager1/Modem/0", "internet", "ipv4", false, "u\n", "p", "chap"); err == nil {
		t.Fatal("control byte in credentials must be refused")
	}
}
