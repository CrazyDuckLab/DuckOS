package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ModemPath is the Agent IPC route for the cellular modem inventory.
const ModemPath = "/agent/v1/modems"

// ModemView is one observed modem. Every field comes from ModemManager
// or is honestly empty; nothing is synthesized.
type ModemView struct {
	Path          string `json:"path"`
	Manufacturer  string `json:"manufacturer,omitempty"`
	Model         string `json:"model,omitempty"`
	State         string `json:"state,omitempty"`
	Operator      string `json:"operator,omitempty"`
	Technology    string `json:"technology,omitempty"`
	SignalPercent int    `json:"signalPercent,omitempty"`
	// Powered/SIM state as ModemManager reports them.
	SIMState string `json:"simState,omitempty"`
}

// ModemInventory is the bounded IPC payload.
type ModemInventory struct {
	SchemaVersion string      `json:"schemaVersion"`
	Supported     bool        `json:"supported"`
	Reason        string      `json:"reason,omitempty"`
	Modems        []ModemView `json:"modems"`
}

// ModemRunner executes mmcli with fixed argv. The production runner
// resolves mmcli through the fixed candidate paths; tests inject
// fakes. No PIN entry, no reset, no connect: the surface is strictly
// read-only observation.
type ModemRunner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

type mmcliRunner struct{}

func (mmcliRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	binary := ""
	for _, fixed := range []string{"/usr/bin/mmcli", "/usr/sbin/mmcli"} {
		if _, err := statFile(fixed); err == nil {
			binary = fixed
			break
		}
	}
	if binary == "" {
		return nil, errors.New("modem: mmcli is not installed")
	}
	ctx2, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx2, binary, args...)
	cmd.Env = []string{"PATH=/usr/bin:/usr/sbin", "LANG=C", "LC_ALL=C"}
	return cmd.Output()
}

// statFile is the seam over os.Stat (tests).
var statFile = os.Stat

var modemPathPattern = regexp.MustCompile(`^/org/freedesktop/ModemManager1/Modem/[0-9]+$`)

// DiscoverModems lists the host's modems through ModemManager. Without
// mmcli the inventory is honestly unsupported with its reason.
func DiscoverModems(ctx context.Context, runner ModemRunner) ModemInventory {
	inv := ModemInventory{SchemaVersion: "1"}
	if runner == nil {
		inv.Reason = "modem runner is not wired"
		return inv
	}
	list, err := runner.Run(ctx, "-L", "--output-json")
	if len(list) > 256<<10 {
		inv.Reason = "ModemManager inventory exceeds bound"
		return inv
	}
	if err != nil {
		inv.Reason = "ModemManager is unavailable"
		return inv
	}
	var parsed struct {
		Modem []struct {
			DBusPath string `json:"dbus-path"`
		} `json:"modem-list"`
	}
	// mmcli -K/--output-json styles differ by release; accept both the
	// JSON object and the keyed plain output.
	var mods []string
	if json.Unmarshal(list, &parsed) == nil && len(parsed.Modem) > 0 {
		for _, m := range parsed.Modem {
			mods = append(mods, m.DBusPath)
		}
	} else {
		var canonical struct {
			Modems []string `json:"modem-list"`
		}
		if json.Unmarshal(list, &canonical) == nil {
			mods = append(mods, canonical.Modems...)
		}
		for _, line := range strings.Split(string(list), "\n") {
			line = strings.TrimSpace(line)
			if modemPathPattern.MatchString(line) {
				mods = append(mods, line)
			}
		}
	}
	inv.Supported = true
	for _, path := range mods {
		if !modemPathPattern.MatchString(path) {
			continue
		}
		view, err := modemDetail(ctx, runner, path)
		if err != nil {
			view = ModemView{Path: path, State: "unknown"}
		}
		inv.Modems = append(inv.Modems, view)
		if len(inv.Modems) >= 16 {
			break
		}
	}
	return inv
}

func modemDetail(ctx context.Context, runner ModemRunner, dbusPath string) (ModemView, error) {
	idx := dbusPath
	if i := strings.LastIndex(dbusPath, "/"); i >= 0 {
		idx = dbusPath[i+1:]
	}
	out, err := runner.Run(ctx, "-m", idx, "--output-json")
	if err != nil {
		return ModemView{}, err
	}
	var m struct {
		Modem struct {
			Manufacturer  string `json:"manufacturer"`
			Model         string `json:"model"`
			State         string `json:"state"`
			OperatorName  string `json:"operator-name,omitempty"`
			SignalQuality struct {
				Value int `json:"value"` // 0..100 as mm reports
			} `json:"signal-quality"`
			// AccessTechnologies appears under "generic" in some
			// releases; both shapes are tolerated.
			Generic struct {
				AccessTechnologies json.RawMessage `json:"access-technologies,omitempty"`
			} `json:"generic"`
		} `json:"modem"`
		Sim struct {
			Properties struct {
				OperatorName string `json:"operator-name,omitempty"`
			} `json:"properties"`
		} `json:"sim"`
		State int `json:"state-fm"`
	}
	if err := json.Unmarshal(out, &m); err != nil {
		return ModemView{}, err
	}
	var canonical struct {
		Modem struct {
			Generic struct {
				Manufacturer string          `json:"manufacturer"`
				Model        string          `json:"model"`
				State        string          `json:"state"`
				Technologies json.RawMessage `json:"access-technologies"`
				Signal       struct {
					Value json.RawMessage `json:"value"`
				} `json:"signal-quality"`
			} `json:"generic"`
			ThreeGPP struct {
				Operator string `json:"operator-name"`
			} `json:"3gpp"`
		} `json:"modem"`
	}
	if json.Unmarshal(out, &canonical) == nil {
		g := canonical.Modem.Generic
		if m.Modem.Manufacturer == "" {
			m.Modem.Manufacturer = g.Manufacturer
		}
		if m.Modem.Model == "" {
			m.Modem.Model = g.Model
		}
		if m.Modem.State == "" {
			m.Modem.State = g.State
		}
		if m.Modem.OperatorName == "" {
			m.Modem.OperatorName = canonical.Modem.ThreeGPP.Operator
		}
		if len(m.Modem.Generic.AccessTechnologies) == 0 {
			var tech []string
			var one string
			if json.Unmarshal(g.Technologies, &tech) == nil {
				m.Modem.Generic.AccessTechnologies, _ = json.Marshal(strings.Join(tech, ", "))
			} else if json.Unmarshal(g.Technologies, &one) == nil {
				m.Modem.Generic.AccessTechnologies, _ = json.Marshal(one)
			}
		}
		if m.Modem.SignalQuality.Value == 0 {
			var num int
			var str string
			if json.Unmarshal(g.Signal.Value, &num) == nil {
				m.Modem.SignalQuality.Value = num
			} else if json.Unmarshal(g.Signal.Value, &str) == nil {
				m.Modem.SignalQuality.Value, _ = strconv.Atoi(str)
			}
		}
	}
	view := ModemView{
		Path:         dbusPath,
		Manufacturer: m.Modem.Manufacturer,
		Model:        m.Modem.Model,
		State:        m.Modem.State,
		Operator:     m.Modem.OperatorName,
		Technology:   "",
		SIMState:     "",
	}
	var technology string
	var technologies []string
	if json.Unmarshal(m.Modem.Generic.AccessTechnologies, &technology) == nil {
		view.Technology = technology
	} else if json.Unmarshal(m.Modem.Generic.AccessTechnologies, &technologies) == nil {
		view.Technology = strings.Join(technologies, ", ")
	}
	if view.Operator == "" {
		view.Operator = m.Sim.Properties.OperatorName
	}
	view.SignalPercent = m.Modem.SignalQuality.Value
	return view, nil
}

// ServeModems answers GET /agent/v1/modems (read-only, Observe).
func (h *Handler) ServeModems(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		problem(w, 405, "method_not_allowed")
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 {
		problem(w, 400, "invalid_request")
		return
	}
	if h.modems == nil {
		problem(w, 503, "modems_unavailable")
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		problem(w, 503, "agent_busy")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	inv := DiscoverModems(ctx, h.modems)
	data, err := json.Marshal(inv)
	if err != nil || len(data) > 64<<10 {
		problem(w, 503, "modems_limit")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// EnableModems wires the modem inventory runner.
func (h *Handler) EnableModems(runner ModemRunner) { h.modems = runner }

// MMcliRunner returns the production mmcli runner.
func MMcliRunner() ModemRunner { return mmcliRunner{} }
