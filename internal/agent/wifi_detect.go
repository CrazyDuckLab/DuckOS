package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/wifi"
)

// WifiProber detects the host's real wireless capability through the
// fixed iw binary. The detection is deliberately narrow: it reports
// whether AP-capable radios exist, which bands each phy serves and
// the regulatory domain. It never mutates radio state and never
// claims a capability the probes did not observe.
//
// On hosts without iw or without radios the prober returns an
// honestly unsupported capability, never a synthesized one.
type WifiProber struct {
	// Run overrides command execution (tests). Nil uses the
	// production exec path with the fixed binary resolution.
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
	// IwBinary overrides the iw binary path (tests). Empty resolves
	// through the fixed candidate list.
	IwBinary string
}

// Detect runs the probes and returns the capability plus the AP
// interfaces observed on the host (empty when none). The topology
// stays empty by design: APs are configured intent, not discovery.
func (p WifiProber) Detect(ctx context.Context) (wifi.Capability, wifi.Topology, error) {
	capability := wifi.Capability{Supported: false, Reason: "no wireless capability reported"}
	topology := wifi.Topology{SchemaVersion: wifi.SchemaVersion}
	run := p.Run
	if run == nil {
		binary, err := resolveIwBinary(p.IwBinary)
		if err != nil {
			capability.Reason = "iw is not installed; wireless administration is unavailable"
			return capability, topology, nil
		}
		run = func(ctx context.Context, _ string, args ...string) ([]byte, error) {
			ctx2, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			return runFixedBinary(ctx2, binary, args...)
		}
	}
	devOut, err := run(ctx, "iw", "dev")
	if err != nil {
		capability.Reason = "iw device inventory failed; wireless state unknown"
		return capability, topology, nil
	}
	if len(devOut) > 256<<10 {
		capability.Reason = "iw device inventory exceeds bound"
		return capability, topology, nil
	}
	interfaces, err := parseIwDevices(devOut)
	if err != nil {
		capability.Reason = "iw device inventory was unreadable"
		return capability, topology, nil
	}
	radios := make([]iwDevice, 0, len(interfaces))
	for _, d := range interfaces {
		if d.Iftype == "AP" || d.Iftype == "managed" || d.Iftype == "station" {
			radios = append(radios, d)
		}
	}
	if len(radios) == 0 {
		capability.Reason = "no wireless network interface present"
		return capability, topology, nil
	}
	// Bands come from the phy inventory; a phy without iw phy output
	// still yields a supported capability with unknown bands.
	bands := map[wifi.Band]bool{}
	phyOut, phyErr := run(ctx, "iw", "phy")
	if phyErr == nil {
		if len(phyOut) <= 512<<10 {
			bands = parseIwBandsFor(phyOut, radios[0].Wiphy)
		}
	}
	if len(bands) > 0 {
		for _, band := range []wifi.Band{wifi.Band2G, wifi.Band5G, wifi.Band6G} {
			if bands[band] {
				capability.Bands = append(capability.Bands, band)
			}
		}
	}
	if len(bands) == 0 {
		capability.Reason = "AP mode and usable bands were not established by the radio probe"
		return capability, topology, nil
	}
	capability.Supported = true
	capability.Reason = ""
	capability.Interface = radios[0].Ifname
	capability.Driver = driverForInterface(radios[0].Ifname)
	if capability.Driver == "" {
		// hostapd on Linux binds radios through the nl80211 driver
		// regardless of the kernel module behind the interface; an
		// unreadable /sys driver link still yields a runnable radio.
		capability.Driver = "nl80211"
	}
	if reg, err := run(ctx, "iw", "reg", "get"); err == nil {
		capability.RegDomain = parseRegDomain(reg)
	}
	return capability, topology, nil
}

type iwDevice struct {
	Ifname string `json:"ifname"`
	Iftype string `json:"iftype"`
	Wiphy  int    `json:"wiphy"`
}

func parseIwDevices(raw []byte) ([]iwDevice, error) {
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
		var devices []iwDevice
		phy := 0
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.Fields(line)
			if len(f) == 0 {
				continue
			}
			if strings.HasPrefix(f[0], "phy#") {
				phy, _ = strconv.Atoi(strings.TrimPrefix(f[0], "phy#"))
			}
			if len(f) == 2 && f[0] == "Interface" {
				if !wifiInterfaceName.MatchString(f[1]) {
					return nil, errors.New("iw: invalid interface")
				}
				devices = append(devices, iwDevice{Ifname: f[1], Wiphy: phy})
			}
			if len(f) == 2 && f[0] == "type" && len(devices) > 0 {
				devices[len(devices)-1].Iftype = f[1]
			}
		}
		if len(devices) == 0 && strings.TrimSpace(string(raw)) != "" {
			return nil, errors.New("iw: unrecognized device inventory")
		}
		return devices, nil
	}

	var devices []iwDevice
	if err := json.Unmarshal(raw, &devices); err != nil {
		return nil, err
	}
	return devices, nil
}

// parseIwBands maps phy frequency inventories to DuckOS bands.
// Frequencies appear as JSON object keys in MHz under each band.
var wifiInterfaceName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,14}$`)
var iwFrequency = regexp.MustCompile(`\* ([0-9]+) MHz`)

func parseIwBands(raw []byte) map[wifi.Band]bool {
	bands := map[wifi.Band]bool{}
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
		// Refuse station-only phys. Presence of a managed interface alone does
		// not establish AP capability.
		hasAP := false
		inModes := false
		for _, line := range strings.Split(string(raw), "\n") {
			trim := strings.TrimSpace(line)
			if trim == "Supported interface modes:" {
				inModes = true
				continue
			}
			if inModes {
				if strings.HasPrefix(trim, "* ") {
					if trim == "* AP" {
						hasAP = true
					}
				} else {
					inModes = false
				}
			}
		}
		if !hasAP {
			return bands
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.Contains(line, "disabled") || strings.Contains(line, "no IR") {
				continue
			}
			m := iwFrequency.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			freq, _ := strconv.Atoi(m[1])
			switch {
			case freq >= 2400 && freq < 2500:
				bands[wifi.Band2G] = true
			case freq >= 4900 && freq < 5925:
				bands[wifi.Band5G] = true
			case freq >= 5925 && freq <= 7125:
				bands[wifi.Band6G] = true
			}
		}
		return bands
	}
	var phys []struct {
		Bands map[string]struct {
			Frequencies map[string]struct {
				Disabled bool `json:"disabled"`
			} `json:"frequencies"`
		} `json:"bands"`
	}
	if err := json.Unmarshal(raw, &phys); err != nil {
		return bands
	}
	for _, phy := range phys {
		for _, band := range phy.Bands {
			for freq, info := range band.Frequencies {
				if info.Disabled {
					continue
				}
				var mhz int
				if _, err := fmt.Sscanf(freq, "%d", &mhz); err != nil {
					continue
				}
				switch {
				case mhz >= 2400 && mhz < 2500:
					bands[wifi.Band2G] = true
				case mhz >= 4900 && mhz < 5950:
					bands[wifi.Band5G] = true
				case mhz >= 5950 && mhz < 7200:
					bands[wifi.Band6G] = true
				}
			}
		}
	}
	return bands
}

// parseRegDomain extracts the country code from `iw reg get`. The
// output begins with "global country XX:" or "country XX:".
func parseRegDomain(raw []byte) string {
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		i := strings.Index(line, "country ")
		if i < 0 {
			continue
		}
		rest := line[i+len("country "):]
		end := strings.IndexAny(rest, ": \t")
		if end <= 0 {
			continue
		}
		code := rest[:end]
		if len(code) == 2 || strings.EqualFold(code, "00") {
			return code
		}
	}
	return ""
}

// driverForInterface reads the owning PCI/USB driver from sysfs.
// Failures return empty: the driver is descriptive, never required.
func driverForInterface(ifname string) string {
	if ifname == "" || runtime.GOOS != "linux" {
		return ""
	}
	raw, err := os.ReadFile("/sys/class/net/" + ifname + "/device/uevent")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "DRIVER=") {
			return strings.TrimPrefix(line, "DRIVER=")
		}
	}
	return ""
}

func resolveIwBinary(override string) (string, error) {
	if override != "" {
		if _, err := os.Stat(override); err == nil {
			return override, nil
		}
		return "", errors.New("iw binary override is not present")
	}
	for _, fixed := range []string{"/usr/sbin/iw", "/sbin/iw", "/usr/bin/iw", "/bin/iw"} {
		if _, err := os.Stat(fixed); err == nil {
			return fixed, nil
		}
	}
	return "", errors.New("iw binary not found")
}

// runFixedBinary executes a resolved binary with argv-only arguments,
// a scrubbed environment and a bounded output, mirroring the agent's
// other process boundaries.
func runFixedBinary(ctx context.Context, binary string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin", "LANG=C", "LC_ALL=C"}
	cmd.Dir = "/"
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return nil, err
	}
	if len(out) > 256<<10 {
		out = out[:256<<10]
	}
	return out, nil
}

// Each AP capability belongs to one phy; another radio's bands are not evidence.
func parseIwBandsFor(raw []byte, phy int) map[wifi.Band]bool {
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
		var radios []json.RawMessage
		if json.Unmarshal(raw, &radios) != nil {
			return map[wifi.Band]bool{}
		}
		for _, radio := range radios {
			var id struct {
				Wiphy int `json:"wiphy"`
			}
			if json.Unmarshal(radio, &id) == nil && id.Wiphy == phy {
				one, _ := json.Marshal([]json.RawMessage{radio})
				return parseIwBands(one)
			}
		}
		return map[wifi.Band]bool{}
	}
	var selected []string
	inside := false
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Wiphy ") {
			inside = strings.TrimSpace(line) == fmt.Sprintf("Wiphy phy%d", phy)
		}
		if inside {
			selected = append(selected, line)
		}
	}
	return parseIwBands([]byte(strings.Join(selected, "\n")))
}
