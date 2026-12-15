// hostapd/service.go: privileged lifecycle host for the managed
// duck-hostapd.service unit.
//
// The host mirrors the owned DNSServiceHost discipline: fixed systemctl
// argv (no shell, no interpolation of operator input), ownership-
// verified unit and config files, capture → mutate → verified readback,
// and honest snapshots that never conflate "inactive" with "failed".
// Enablement (systemctl enable) stays outside this primitive's
// authority: boot activation is owned by the Agent's startup
// reconciliation, which activates the service when a configured,
// supported AP plan exists.
package hostapd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
	serviceunit "github.com/CrazyDuckLab/DuckOS/packaging/systemd"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// UnitName is the managed systemd unit.
const UnitName = "duck-hostapd.service"

// UnitPath is the exact on-disk location the ownership check pins.
const UnitPath = "/etc/systemd/system/" + UnitName

// ConfigPath is the rendered configuration hostapd runs. It contains
// resolved passphrases and is written 0600 root-only.
const ConfigPath = "/etc/duckos/hostapd.conf"

// ConfigDir is the managed configuration directory.
const ConfigDir = "/etc/duckos"

// MaxConfigBytes bounds the rendered configuration.
const MaxConfigBytes = 64 << 10

// Snapshot is the lifecycle readback. Active is process evidence
// (ActiveState=active + SubState=running + MainPID>0), not radio
// readiness.
type Snapshot struct {
	Version int    `json:"version"`
	Loaded  bool   `json:"loaded"`
	Active  bool   `json:"active"`
	Failed  bool   `json:"failed"`
	Enabled bool   `json:"enabled"`
	MainPID uint64 `json:"mainPid,omitempty"`
}

// BinaryMissing reports that hostapd is not installed. The capability
// gate maps this to an honest "unsupported" instead of a generic
// failure.
type BinaryMissingError struct{ Path string }

func (e *BinaryMissingError) Error() string {
	return "hostapd binary is not installed"
}

// ServiceHost owns the unit lifecycle.
type ServiceHost struct {
	mu         sync.Mutex
	validate   func() error
	run        func(context.Context, ...string) ([]byte, error)
	readUnit   func() ([]byte, error)
	readConfig func() ([]byte, error)
	write      func([]byte) error
	removeConf func() error
}

// NewServiceHost builds the production host. It requires a privileged
// Linux agent; every filesystem touch is guarded the same way the DNS
// service host guards its unit.
func NewServiceHost() (*ServiceHost, error) {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return nil, errors.New("hostapd service control requires a privileged Linux Agent")
	}
	h := &ServiceHost{
		run:        runSystemctl,
		readUnit:   func() ([]byte, error) { return os.ReadFile(UnitPath) },
		readConfig: func() ([]byte, error) { return privatefile.Read(ConfigPath, MaxConfigBytes) },
		write:      writeManagedConfig,
		removeConf: removeManagedConfig,
	}
	h.validate = h.UnitOwnership
	return h, nil
}

// NewTestServiceHost builds a host over injected seams. Tests only;
// production wiring must use NewServiceHost.
func NewTestServiceHost(
	run func(context.Context, ...string) ([]byte, error),
	readUnit, readConfig func() ([]byte, error),
	write func([]byte) error,
	removeConf func() error,
) *ServiceHost {
	return &ServiceHost{run: run, readUnit: readUnit, readConfig: readConfig, write: write, removeConf: removeConf}
}

func runSystemctl(ctx context.Context, args ...string) ([]byte, error) {
	ctx2, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx2, "/usr/bin/systemctl", args...)
	cmd.Env = []string{"LANG=C", "LC_ALL=C", "PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			msg := ee.Stderr
			if len(msg) > 300 {
				msg = msg[:300]
			}
			return out, fmt.Errorf("systemctl %s: %s", args[0], bytes.TrimRight(msg, "\n"))
		}
		return out, fmt.Errorf("systemctl %s: %w", args[0], err)
	}
	return out, nil
}

// ShowFields are the unit properties the observation reads. Fixed
// argv, no interpolation.
var ShowFields = []string{
	"LoadState", "ActiveState", "SubState", "FragmentPath", "UnitFileState", "MainPID",
}

// Observe reads the unit lifecycle evidence.
func (h *ServiceHost) Observe(ctx context.Context) (Snapshot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.observe(ctx)
}

func (h *ServiceHost) observe(ctx context.Context) (Snapshot, error) {
	if h.run == nil {
		return Snapshot{}, errors.New("hostapd service runner is not wired")
	}
	out, err := h.run(ctx, append([]string{"show", "--property=" + strings.Join(ShowFields, ",")}, UnitName)...)
	if err != nil {
		// systemctl show on an unloaded unit still answers; a hard
		// failure here means systemd itself is unusable.
		return Snapshot{}, err
	}
	vals := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		key, val, ok := strings.Cut(line, "=")
		if !ok || key == "" {
			return Snapshot{}, errors.New("hostapd: unexpected systemctl show output")
		}
		if _, duplicate := vals[key]; duplicate {
			return Snapshot{}, errors.New("hostapd: duplicate systemctl property")
		}
		vals[key] = val
	}
	for _, key := range ShowFields {
		if _, ok := vals[key]; !ok {
			return Snapshot{}, errors.New("hostapd: missing systemctl property")
		}
	}

	snap := Snapshot{Version: 1}
	if vals["LoadState"] == "loaded" {
		snap.Loaded = true
	} else {
		// Not loaded: the unit file is not installed. Everything else
		// is honestly zero.
		return snap, nil
	}
	if vals["FragmentPath"] != UnitPath {
		return snap, errors.New("hostapd: loaded unit fragment differs from the owned path")
	}
	snap.Enabled = vals["UnitFileState"] == "enabled"
	pid, _ := strconv.ParseUint(vals["MainPID"], 10, 64)
	snap.MainPID = pid
	switch {
	case vals["ActiveState"] == "active" && vals["SubState"] == "running" && pid > 0:
		snap.Active = true
	case vals["ActiveState"] == "failed":
		snap.Failed = true
	}
	return snap, nil
}

// UnitOwnership verifies the on-disk unit file matches the shipped
// artifact: root-owned, not group/world writable, no extra links,
// inside a root-owned non-group-writable /etc/systemd/system.
func (h *ServiceHost) UnitOwnership() error {
	if h.readUnit == nil {
		return errors.New("hostapd unit reader is not wired")
	}
	for _, path := range []string{"/etc", "/etc/systemd", "/etc/systemd/system"} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
			return fmt.Errorf("hostapd: unsafe unit directory %s", path)
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != 0 {
			return fmt.Errorf("hostapd: unit directory %s is not root-owned", path)
		}
	}
	info, err := os.Lstat(UnitPath)
	if err != nil {
		return fmt.Errorf("hostapd: owned unit is missing: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 {
		return errors.New("hostapd: owned unit has unsafe mode")
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != 0 || st.Nlink != 1 {
		return errors.New("hostapd: owned unit has unsafe ownership or links")
	}
	raw, err := h.readUnit()
	if err != nil || !bytes.Equal(raw, []byte(serviceunit.Hostapd())) {
		return errors.New("hostapd: owned unit differs from shipped content")
	}
	return nil
}

// SetActive moves the unit to the requested lifecycle state and
// verifies the readback. Starting requires the unit to be installed
// (Loaded) — the installer owns that.
func (h *ServiceHost) SetActive(ctx context.Context, active bool) (Snapshot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.validate != nil {
		if err := h.validate(); err != nil {
			return Snapshot{}, err
		}
	}
	if active {
		if _, err := h.run(ctx, "start", UnitName); err != nil {
			return Snapshot{}, err
		}
	} else {
		if _, err := h.run(ctx, "stop", UnitName); err != nil {
			return Snapshot{}, err
		}
	}
	snap, err := h.observe(ctx)
	if err != nil {
		return snap, err
	}
	if snap.Active != active {
		return snap, fmt.Errorf("hostapd: readback disagrees (want active=%v)", active)
	}
	return snap, nil
}

// Restart bounces the unit and verifies the readback.
func (h *ServiceHost) Restart(ctx context.Context) (Snapshot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.validate != nil {
		if err := h.validate(); err != nil {
			return Snapshot{}, err
		}
	}
	if _, err := h.run(ctx, "restart", UnitName); err != nil {
		return Snapshot{}, err
	}
	snap, err := h.observe(ctx)
	if err != nil {
		return snap, err
	}
	if !snap.Active {
		return snap, errors.New("hostapd: service is not running after restart")
	}
	return snap, nil
}

// ReloadOrTryRestart applies a configuration refresh that must not
// drop clients when the daemon can reload in place.
func (h *ServiceHost) ReloadOrTryRestart(ctx context.Context) (Snapshot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.validate != nil {
		if err := h.validate(); err != nil {
			return Snapshot{}, err
		}
	}
	if _, err := h.run(ctx, "reload-or-restart", UnitName); err != nil {
		return Snapshot{}, err
	}
	snap, err := h.observe(ctx)
	if err != nil {
		return snap, err
	}
	if !snap.Active {
		return snap, errors.New("hostapd: service is not running after reload")
	}
	return snap, nil
}

// WriteConfig atomically installs the rendered configuration. The
// directory is created root-only; the file is 0600 because the
// rendered text contains resolved passphrases. A previous config is
// returned so the apply pipeline can roll back byte-for-byte.
func (h *ServiceHost) WriteConfig(conf []byte) (previous []byte, existed bool, err error) {
	if h.write == nil {
		return nil, false, errors.New("hostapd config writer is not wired")
	}
	if len(conf) == 0 || len(conf) > MaxConfigBytes {
		return nil, false, fmt.Errorf("hostapd: config size %d out of range", len(conf))
	}
	if h.readConfig != nil {
		raw, rerr := h.readConfig()
		if rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			return nil, false, errors.New("hostapd: previous configuration is unreadable")
		}
		if rerr == nil {
			previous, existed = raw, true
		}
	}
	if err := h.write(conf); err != nil {
		return previous, existed, err
	}
	return previous, existed, nil
}

// RestoreConfig puts a previous configuration back during rollback.
func (h *ServiceHost) RestoreConfig(previous []byte, existed bool) error {
	if !existed {
		if h.removeConf == nil {
			return errors.New("hostapd config remover is not wired")
		}
		return h.removeConf()
	}
	if h.write == nil {
		return errors.New("hostapd config writer is not wired")
	}
	return h.write(previous)
}

// CurrentConfig returns the installed configuration bytes, if any.
func (h *ServiceHost) CurrentConfig() ([]byte, bool, error) {
	if h.readConfig == nil {
		return nil, false, errors.New("hostapd config reader is not wired")
	}
	raw, err := h.readConfig()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if len(raw) > MaxConfigBytes {
		return nil, true, errors.New("hostapd: installed config exceeds limit")
	}
	return raw, true, nil
}

// writeManagedConfig installs the rendered file with full ownership
// checks on /etc/duckos. Same discipline as the DNS unit reader.
func writeManagedConfig(conf []byte) error {
	for _, path := range []string{"/etc", ConfigDir} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
			return fmt.Errorf("hostapd: unsafe config directory %s", path)
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != 0 {
			return fmt.Errorf("hostapd: config directory %s is not root-owned", path)
		}
	}
	return privatefile.Write(ConfigPath, conf, MaxConfigBytes)
}

func removeManagedConfig() error {
	info, err := os.Lstat(ConfigPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("hostapd: managed config path is not a regular file")
	}
	if err := os.Remove(ConfigPath); err != nil {
		return err
	}
	return privatefile.SyncDirectory(ConfigDir)
}

// BinaryInstalled reports whether the hostapd binary exists at the
// packaged path. Absence is capability evidence, not an error. The
// method form satisfies the Agent's WifiServiceBoundary.
func (h *ServiceHost) BinaryInstalled() bool { return binaryInstalled() }

// BinaryInstalled reports whether the hostapd binary exists at the
// packaged path. Absence is capability evidence, not an error.
func binaryInstalled() bool {
	for _, p := range []string{"/usr/sbin/hostapd", "/usr/bin/hostapd"} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}
