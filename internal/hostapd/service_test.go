package hostapd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeCtl builds a systemctl runner over a scriptable state.
type fakeCtl struct {
	state    string // "loaded+active", "loaded", "missing", "failed"
	commands []string
	failNext string
}

func (f *fakeCtl) run(_ context.Context, args ...string) ([]byte, error) {
	f.commands = append(f.commands, strings.Join(args, " "))
	if f.failNext != "" && args[0] == f.failNext {
		f.failNext = ""
		return nil, errors.New("injected failure")
	}
	switch args[0] {
	case "show":
		switch f.state {
		case "loaded+active":
			return []byte("MainPID=4242\nLoadState=loaded\nSubState=running\nActiveState=active\nFragmentPath=" + UnitPath + "\nUnitFileState=enabled\n"), nil
		case "failed":
			return []byte("LoadState=loaded\nActiveState=failed\nSubState=failed\nFragmentPath=" + UnitPath + "\nUnitFileState=enabled\nMainPID=0\n"), nil
		case "missing":
			return []byte("LoadState=not-found\nActiveState=inactive\nSubState=dead\nFragmentPath=\nUnitFileState=\nMainPID=0\n"), nil
		default:
			return []byte("LoadState=loaded\nActiveState=inactive\nSubState=dead\nFragmentPath=" + UnitPath + "\nUnitFileState=disabled\nMainPID=0\n"), nil
		}
	case "start":
		f.state = "loaded+active"
	case "stop":
		f.state = "loaded"
	case "restart", "reload-or-restart":
		if f.state == "loaded+active" || f.state == "loaded" {
			f.state = "loaded+active"
		}
	}
	return []byte{}, nil
}

func TestObserveStates(t *testing.T) {
	h := NewTestServiceHost((&fakeCtl{state: "loaded+active"}).run,
		func() ([]byte, error) { return []byte("[Unit]\n"), nil }, nil, nil, nil)
	snap, err := h.Observe(context.Background())
	if err != nil || !snap.Active || !snap.Loaded || snap.MainPID != 4242 {
		t.Fatalf("active observe: %+v err=%v", snap, err)
	}
	f2 := &fakeCtl{state: "loaded"}
	h2 := NewTestServiceHost(f2.run, nil, nil, nil, nil)
	snap2, err := h2.Observe(context.Background())
	if err != nil || snap2.Active || snap2.Failed {
		t.Fatalf("inactive observe: %+v err=%v", snap2, err)
	}
	f3 := &fakeCtl{state: "missing"}
	h3 := NewTestServiceHost(f3.run, nil, nil, nil, nil)
	snap3, err := h3.Observe(context.Background())
	if err != nil || snap3.Loaded {
		t.Fatalf("missing observe: %+v err=%v", snap3, err)
	}
	f4 := &fakeCtl{state: "failed"}
	h4 := NewTestServiceHost(f4.run, nil, nil, nil, nil)
	snap4, err := h4.Observe(context.Background())
	if err != nil || !snap4.Failed {
		t.Fatalf("failed observe: %+v err=%v", snap4, err)
	}
}

func TestSetActiveVerifiesReadback(t *testing.T) {
	f := &fakeCtl{state: "loaded"}
	h := NewTestServiceHost(f.run, nil, nil, nil, nil)
	snap, err := h.SetActive(context.Background(), true)
	if err != nil || !snap.Active {
		t.Fatalf("start: %+v err=%v", snap, err)
	}
	if !strings.Contains(strings.Join(f.commands, ";"), "start "+UnitName) {
		t.Fatalf("expected fixed start argv, got %v", f.commands)
	}
	if _, err := h.SetActive(context.Background(), false); err != nil {
		t.Fatalf("stop: %v", err)
	}
}

func TestRestartFailsWhenServiceNotRunning(t *testing.T) {
	f := &fakeCtl{state: "loaded", failNext: "restart"}
	h := NewTestServiceHost(f.run, nil, nil, nil, nil)
	if _, err := h.Restart(context.Background()); err == nil {
		t.Fatal("injected restart failure must surface")
	}
}

func TestWriteConfigAtomicAndRollback(t *testing.T) {
	dir := t.TempDir()
	confPath := filepath.Join(dir, "hostapd.conf")
	readConfig := func() ([]byte, error) { return os.ReadFile(confPath) }
	write := func(b []byte) error { return os.WriteFile(confPath, b, 0600) }
	remove := func() error { return os.Remove(confPath) }
	h := NewTestServiceHost(nil, nil, readConfig, write, remove)

	_, _, err := h.WriteConfig([]byte("interface=uap0\nssid=a\n"))
	if err != nil {
		t.Fatalf("first write: %v", err)
	}
	second, existed2, err := h.WriteConfig([]byte("interface=uap0\nssid=b\n"))
	if err != nil || !existed2 || string(second) != "interface=uap0\nssid=a\n" {
		t.Fatalf("second write previous=%q existed=%v err=%v", second, existed2, err)
	}
	if err := h.RestoreConfig(second, existed2); err != nil {
		t.Fatalf("restore: %v", err)
	}
	raw, _ := os.ReadFile(confPath)
	if string(raw) != "interface=uap0\nssid=a\n" {
		t.Fatalf("restore mismatch: %q", raw)
	}
	if err := h.RestoreConfig(nil, false); err != nil {
		t.Fatalf("remove on rollback: %v", err)
	}
	if _, err := os.Stat(confPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("config should be gone")
	}
}

func TestCurrentConfigHonestEmpty(t *testing.T) {
	dir := t.TempDir()
	h := NewTestServiceHost(nil, nil,
		func() ([]byte, error) { return os.ReadFile(filepath.Join(dir, "absent.conf")) },
		nil, nil)
	raw, existed, err := h.CurrentConfig()
	if err != nil || existed || raw != nil {
		t.Fatalf("want empty, got %q existed=%v err=%v", raw, existed, err)
	}
}

func TestServiceOwnershipFailurePrecedesAllCommands(t *testing.T) {
	for _, op := range []string{"start", "stop", "restart", "reload"} {
		t.Run(op, func(t *testing.T) {
			called := false
			h := NewTestServiceHost(func(context.Context, ...string) ([]byte, error) { called = true; return nil, nil }, nil, nil, nil, nil)
			h.validate = func() error { return errors.New("unit content differs") }
			var err error
			switch op {
			case "start":
				_, err = h.SetActive(context.Background(), true)
			case "stop":
				_, err = h.SetActive(context.Background(), false)
			case "restart":
				_, err = h.Restart(context.Background())
			case "reload":
				_, err = h.ReloadOrTryRestart(context.Background())
			}
			if err == nil || called {
				t.Fatal("unit ownership failure did not block mutation")
			}
		})
	}
}
func TestUnreadablePreviousConfigIsNeverOverwritten(t *testing.T) {
	called := false
	h := NewTestServiceHost(nil, nil, func() ([]byte, error) { return nil, errors.New("EIO") }, func([]byte) error { called = true; return nil }, nil)
	if _, _, err := h.WriteConfig([]byte("new")); err == nil || called {
		t.Fatal("unreadable previous configuration overwritten")
	}
}
