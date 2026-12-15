// agent/conntrack_host.go: live connection observation. The host
// reads the real kernel conntrack table (/proc/net/nf_conntrack) and
// projects a bounded, read-only view for the firewall connections
// page. No synthetic entries; a missing table (module unloaded) is an
// honest unsupported verdict.
package agent

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strings"
)

// ConntrackPath is the Agent IPC route for the conntrack surface.
const ConntrackPath = "/agent/v1/conntrack"

// ConntrackMaxEntries bounds one readback.
const ConntrackMaxEntries = 2000

// ConntrackEntry is one observed connection.
type ConntrackEntry struct {
	Protocol string `json:"protocol"`
	SrcIP    string `json:"srcIp"`
	SrcPort  string `json:"srcPort,omitempty"`
	DstIP    string `json:"dstIp"`
	DstPort  string `json:"dstPort,omitempty"`
	State    string `json:"state,omitempty"`
	Timeout  string `json:"timeout,omitempty"`
	// HasReply marks that the kernel also tracks a reply tuple for
	// this connection; the projection itself always shows the
	// original tuple.
	HasReply bool `json:"hasReply"`
}

// ConntrackSnapshot is the bounded IPC payload.
type ConntrackSnapshot struct {
	SchemaVersion int              `json:"schemaVersion"`
	Available     bool             `json:"available"`
	Reason        string           `json:"reason,omitempty"`
	Total         int              `json:"total"`
	Entries       []ConntrackEntry `json:"entries"`
}

// ReadConntrack parses the real table. Line shape:
//
//	ipv4 2 tcp 6 431999 ESTABLISHED src=10.0.0.5 dst=142.250.0.1 sport=51000 dport=443 [UNREPLIED or src=... dst=... sport=... dport=...]
func ReadConntrack(path string, limit int) ConntrackSnapshot {
	snap := ConntrackSnapshot{SchemaVersion: 1, Entries: []ConntrackEntry{}}
	f, err := os.Open(path)
	if err != nil {
		snap.Reason = "conntrack table is not available (module not loaded or not permitted)"
		return snap
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 64<<10)
	for sc.Scan() {
		line := sc.Text()
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		// Canonical layout: <family> <ip-version> <proto> <protonum>
		// <timeout> [<state>] src=... — the timeout is positional;
		// free-form scanning would catch the family field.
		e := ConntrackEntry{Protocol: fields[2]}
		if len(fields) > 4 && isAllDigits(fields[4]) {
			e.Timeout = fields[4]
		}
		if len(fields) > 5 && !strings.HasPrefix(fields[5], "src=") && !strings.HasPrefix(fields[5], "[") {
			e.State = fields[5]
		}
		// The table always carries the original tuple first and the
		// reply tuple second; count the endpoint fields instead of
		// relying on optional markers like [UNREPLIED].
		srcSeen, dstSeen := 0, 0
		for _, kv := range fields {
			switch {
			case strings.HasPrefix(kv, "src="):
				srcSeen++
				if srcSeen == 1 {
					e.SrcIP = strings.TrimPrefix(kv, "src=")
				} else {
					e.HasReply = true
				}
			case strings.HasPrefix(kv, "dst="):
				dstSeen++
				if dstSeen == 1 {
					e.DstIP = strings.TrimPrefix(kv, "dst=")
				}
			case strings.HasPrefix(kv, "sport="):
				if srcSeen == 1 && e.SrcPort == "" {
					e.SrcPort = strings.TrimPrefix(kv, "sport=")
				}
			case strings.HasPrefix(kv, "dport="):
				if dstSeen == 1 && e.DstPort == "" {
					e.DstPort = strings.TrimPrefix(kv, "dport=")
				}
			}
		}
		if e.SrcIP == "" || e.DstIP == "" {
			continue
		}
		snap.Total++
		if len(snap.Entries) < limit {
			snap.Entries = append(snap.Entries, e)
		}
	}
	// Deterministic order: newest timeouts last; sort by protocol,
	// src, dst for stable pagination.
	sort.Slice(snap.Entries, func(i, k int) bool {
		a, b := snap.Entries[i], snap.Entries[k]
		if a.Protocol != b.Protocol {
			return a.Protocol < b.Protocol
		}
		if a.SrcIP != b.SrcIP {
			return a.SrcIP < b.SrcIP
		}
		return a.DstIP < b.DstIP
	})
	snap.Available = true
	return snap
}

// isAllDigits reports whether s is a non-empty decimal number.
func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ServeConntrack answers GET /agent/v1/conntrack.
func (h *Handler) ServeConntrack(w http.ResponseWriter, r *http.Request) {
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
	snap := ReadConntrack("/proc/net/nf_conntrack", ConntrackMaxEntries)
	data, err := json.Marshal(snap)
	if err != nil || len(data) > 512<<10 {
		problem(w, 503, "conntrack_limit")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
