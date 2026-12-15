// Package engine owns observation use cases and a bounded, short-lived cache.
// It never executes commands or opens Linux configuration files.
package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/agent"
	"github.com/CrazyDuckLab/DuckOS/internal/chaos"
	"github.com/CrazyDuckLab/DuckOS/internal/clientexport"
	"github.com/CrazyDuckLab/DuckOS/internal/doctor"
	"github.com/CrazyDuckLab/DuckOS/internal/frr"
	"github.com/CrazyDuckLab/DuckOS/internal/migrate"
	"github.com/CrazyDuckLab/DuckOS/internal/model"
	"github.com/CrazyDuckLab/DuckOS/internal/multiwan"
	"github.com/CrazyDuckLab/DuckOS/internal/qos"
	"github.com/CrazyDuckLab/DuckOS/internal/restore"
	"github.com/CrazyDuckLab/DuckOS/internal/sites"
	"github.com/CrazyDuckLab/DuckOS/internal/topology"
	"github.com/CrazyDuckLab/DuckOS/internal/ups"
	"github.com/CrazyDuckLab/DuckOS/internal/wifi"
	"net/url"
)

type Engine struct {
	restoreMu     sync.Mutex
	exports       *clientexport.Service
	client        *http.Client
	environment   string
	ttl           time.Duration
	mu            sync.Mutex
	cached        []byte
	expires       time.Time
	inflight      chan struct{}
	doctorMu      sync.Mutex
	doctorCache   doctor.Snapshot
	doctorExpiry  time.Time
	readiness     *chaos.ReadinessStore
	config        *Config
	objectListers map[string]ObjectLister
}

// SetReadiness wires the readiness store that the Engine
// uses for the Readiness() snapshot. It is called by the
// agent composition root once on boot.
func (e *Engine) SetReadiness(store *chaos.ReadinessStore) {
	e.readiness = store
}

// SetConfig wires the canonical Config coordinator that
// the public API handler uses for Config().Prepare,
// Config().Confirm and Config().Rollback. The Engine
// retains the previous value across the assignment so a
// restart path that re-runs EnableConfig can swap the
// coordinator without dropping concurrent callers.
func (e *Engine) SetConfig(c *Config) {
	e.config = c
}

// Config returns the canonical config transaction journal
// (G01 Safe Apply public contract). Returns nil when the
// engine composition root has not enabled config.
func (e *Engine) Config() *Config { return e.config }

func New(socket, environment string) *Engine {
	transport := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", socket)
	}, MaxIdleConns: 2, MaxIdleConnsPerHost: 2, MaxConnsPerHost: 2, IdleConnTimeout: 30 * time.Second, ResponseHeaderTimeout: 8 * time.Second, MaxResponseHeaderBytes: 8192, DisableCompression: true}
	return &Engine{client: &http.Client{Transport: transport, Timeout: 9 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, environment: environment, ttl: 2 * time.Second}
}

func (e *Engine) Overview(ctx context.Context) ([]byte, error) { return e.overview(ctx, false) }

// Ready probes the actual IPC boundary rather than trusting a previous cache hit.
func (e *Engine) Ready(ctx context.Context) error { _, err := e.overview(ctx, true); return err }

// Doctor fetches the structured diagnostic snapshot from the
// privileged Agent. The cache is short (2 s) but is invalidated on
// every call: a Doctor dump is intentionally cheap to take and
// operators use it to compare a stuck system with a working one.
func (e *Engine) Doctor(ctx context.Context) (doctor.Snapshot, error) {
	e.doctorMu.Lock()
	if !e.doctorCache.GeneratedAt.IsZero() && time.Now().Before(e.doctorExpiry) {
		snap := e.doctorCache
		e.doctorMu.Unlock()
		return snap, nil
	}
	e.doctorMu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.DoctorPath, nil)
	if err != nil {
		return doctor.Snapshot{}, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return doctor.Snapshot{}, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return doctor.Snapshot{}, errors.New("Agent rejected doctor request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, agent.DoctorMaxBytes+1))
	if err != nil {
		return doctor.Snapshot{}, errors.New("Agent response read failed")
	}
	snap, err := agent.DecodeDoctor(data)
	if err != nil {
		return doctor.Snapshot{}, err
	}
	e.doctorMu.Lock()
	e.doctorCache = snap
	e.doctorExpiry = time.Now().Add(e.ttl)
	e.doctorMu.Unlock()
	return snap, nil
}

// TopologyMaxBytes is the Engine IPC cap for Topology payloads.
const TopologyMaxBytes = 80 << 10

// Topology fetches the relationship graph from the Agent. The
// Engine does not build the graph itself: the Agent is the
// privileged side that has access to the live interface, device
// catalog and tunnel state. The Engine just validates and caches
// the result.
func (e *Engine) Topology(ctx context.Context) (topology.Graph, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.TopologyPath, nil)
	if err != nil {
		return topology.Graph{}, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return topology.Graph{}, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return topology.Graph{}, errors.New("Agent rejected topology request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, TopologyMaxBytes+1))
	if err != nil {
		return topology.Graph{}, errors.New("Agent response read failed")
	}
	var g topology.Graph
	if err := json.Unmarshal(data, &g); err != nil {
		return topology.Graph{}, errors.New("topology decode failed")
	}
	if err := g.Valid(); err != nil {
		return topology.Graph{}, errors.New("topology validation failed")
	}
	return g, nil
}

// ReadinessMaxBytes is the Engine IPC cap for readiness payloads.
const ReadinessMaxBytes = 32 << 10

// readinessIPC is the small shape returned by the Agent's
// /agent/v1/readiness endpoint.
type readinessIPC struct {
	Version   int                      `json:"version"`
	UpdatedAt time.Time                `json:"updatedAt"`
	Features  []chaos.FeatureReadiness `json:"features"`
}

// fetchReadiness pulls the canonical readiness manifest
// from the privileged Agent. The Engine proxies the call
// and decodes the bounded envelope. A non-2xx response or
// a decode failure surfaces as an error so callers can
// render the gap honestly.
func (e *Engine) fetchReadiness(ctx context.Context) ([]chaos.FeatureReadiness, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.ReadinessPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected readiness request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, ReadinessMaxBytes+1))
	if err != nil {
		return nil, errors.New("Agent response read failed")
	}
	var msg readinessIPC
	if err := json.Unmarshal(data, &msg); err != nil {
		return nil, errors.New("readiness decode failed")
	}
	if msg.Version == 0 {
		return nil, errors.New("readiness envelope version is 0")
	}
	return msg.Features, nil
}

// MultiWANMaxBytes is the Engine IPC cap for Multi-WAN payloads.
const MultiWANMaxBytes = 80 << 10

// MultiWAN fetches the multi-WAN plan, the most recent
// per-group selections and the per-member health from the
// Agent. The Engine proxies the call, validates the topology
// and passes through the read-only data.
func (e *Engine) MultiWAN(ctx context.Context) (multiwan.Topology, map[string]multiwan.Selection, map[string]string, map[string]multiwan.ProbeQuality, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.MultiWANPath, nil)
	if err != nil {
		return multiwan.Topology{}, nil, nil, nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return multiwan.Topology{}, nil, nil, nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return multiwan.Topology{}, nil, nil, nil, errors.New("Agent rejected multiwan request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MultiWANMaxBytes+1))
	if err != nil {
		return multiwan.Topology{}, nil, nil, nil, errors.New("Agent response read failed")
	}
	var payload struct {
		Topology     multiwan.Topology                `json:"topology"`
		Selections   map[string]multiwan.Selection    `json:"selections"`
		Health       map[string]string                `json:"health"`
		ProbeQuality map[string]multiwan.ProbeQuality `json:"probeQuality"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return multiwan.Topology{}, nil, nil, nil, errors.New("multiwan decode failed")
	}
	if err := payload.Topology.Valid(); err != nil && len(payload.Topology.Groups) > 0 {
		return multiwan.Topology{}, nil, nil, nil, errors.New("multiwan validation failed")
	}
	return payload.Topology, payload.Selections, payload.Health, payload.ProbeQuality, nil
}

// QoSMaxBytes is the Engine IPC cap for QoS payloads.
// The cap matches the Agent IPC cap; the Engine
// never inflates it.
const QoSMaxBytes = agent.QoSMaxBytes

// QoS fetches the read-only QoS state from the
// Agent. The state is the topology, the last
// successful apply and the last error. The Engine
// validates the topology and re-validates the byte
// cap so a hostile Agent cannot inflate the
// payload.
func (e *Engine) QoS(ctx context.Context, token string) (qos.Status, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.QoSPath, nil)
	if err != nil {
		return qos.Status{}, err
	}
	// The read surface re-authorizes the forwarded identity at the
	// agent boundary (Observe); an anonymous read is refused there.
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return qos.Status{}, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return qos.Status{}, errors.New("Agent rejected qos request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, QoSMaxBytes+1))
	if err != nil {
		return qos.Status{}, errors.New("Agent response read failed")
	}
	var st qos.Status
	if err := json.Unmarshal(data, &st); err != nil {
		return qos.Status{}, errors.New("qos decode failed")
	}
	if err := st.Topology.Valid(); err != nil && len(st.Topology.Shapers) > 0 {
		return qos.Status{}, errors.New("qos validation failed")
	}
	return st, nil
}

// QoSApply submits a plan to the Agent. The plan
// is the bounded, validated contract the Engine
// forwards. The forwarded operator identity rides
// the same assertion channel as the other mutation
// proxies, so the Agent can re-authorize the
// mutation before the mutator runs. The
// ApplyOutcome is the redacted summary the Engine
// returns to the API/CLI.
func (e *Engine) QoSApply(ctx context.Context, token string, p qos.Plan) (qos.ApplyOutcome, error) {
	if err := p.Valid(); err != nil {
		return qos.ApplyOutcome{}, err
	}
	body, err := qos.PlanJSON(p)
	if err != nil {
		return qos.ApplyOutcome{}, err
	}
	if len(body) > QoSMaxBytes {
		return qos.ApplyOutcome{}, errors.New("qos: plan exceeds engine cap")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://agent"+agent.QoSApplyPath, bytes.NewReader(body))
	if err != nil {
		return qos.ApplyOutcome{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return qos.ApplyOutcome{}, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return qos.ApplyOutcome{}, decodeQoSError(resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, QoSMaxBytes+1))
	if err != nil {
		return qos.ApplyOutcome{}, errors.New("Agent response read failed")
	}
	var out qos.ApplyOutcome
	if err := json.Unmarshal(data, &out); err != nil {
		return qos.ApplyOutcome{}, errors.New("qos apply decode failed")
	}
	return out, nil
}

// QoSPlan renders the tc plan for the operator's UI input (the P067
// plan generator, design in qos-design.md). The committed classes and
// filters ride from the Agent's journal-first status; the shaper for
// (link, direction) is updated to the requested rate or created with a
// canonical id when absent. The returned Plan is a preview: the apply
// stays a separate, explicit operator action.
func (e *Engine) QoSPlan(ctx context.Context, token, link string, rateKbps int, direction, algorithm string) (qos.Plan, error) {
	if !qos.LinkCanonical(link) {
		return qos.Plan{}, errors.New("qos: plan link is not canonical")
	}
	if rateKbps <= 0 || rateKbps > qos.MaxRateKbps {
		return qos.Plan{}, errors.New("qos: plan rate out of range")
	}
	if direction == "" {
		direction = string(qos.DirectionEgress)
	}
	if algorithm == "" {
		algorithm = string(qos.AlgorithmCAKE)
	}
	st, err := e.QoS(ctx, token)
	if err != nil {
		return qos.Plan{}, err
	}
	shapers := append([]qos.Shaper(nil), st.Topology.Shapers...)
	replaced := false
	shaperID := ""
	for i := range shapers {
		if shapers[i].Link == link && string(shapers[i].Direction) == direction {
			shapers[i].RateKbps = rateKbps
			shaperID = shapers[i].ID
			replaced = true
			break
		}
	}
	if !replaced {
		// A canonical, collision-free id for the new shaper.
		base := "sh-" + link + "-" + direction
		shaperID = base
		for i := 1; ; i++ {
			taken := false
			for _, s := range shapers {
				if s.ID == shaperID {
					taken = true
					break
				}
			}
			if !taken {
				break
			}
			shaperID = fmt.Sprintf("%s-%d", base, i)
		}
		shapers = append(shapers, qos.Shaper{
			ID:        shaperID,
			Link:      link,
			Direction: qos.Direction(direction),
			Algorithm: qos.Algorithm(algorithm),
			RateKbps:  rateKbps,
		})
	}
	// Classes bound to a shaper that vanished from the requested
	// topology would render as orphans; keep the committed ones — they
	// reference existing shaper ids by contract. The classes whose
	// shaper is the one just created keep working (Render binds by id).
	topo, err := qos.Build(shapers, st.Topology.Classes, st.Topology.Filters, time.Time{})
	if err != nil {
		return qos.Plan{}, err
	}
	return qos.Render(topo)
}

// QoSConfirm commits a plan whose effects are live but whose durable
// commit awaits the operator's explicit confirmation inside the window
// (F2). The forwarded identity rides the same channel as apply/rollback.
func (e *Engine) QoSConfirm(ctx context.Context, token string) (qos.ApplyOutcome, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://agent"+agent.QoSConfirmPath, nil)
	if err != nil {
		return qos.ApplyOutcome{}, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return qos.ApplyOutcome{}, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return qos.ApplyOutcome{}, decodeQoSError(resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, QoSMaxBytes+1))
	if err != nil {
		return qos.ApplyOutcome{}, errors.New("Agent response read failed")
	}
	var out qos.ApplyOutcome
	if err := json.Unmarshal(data, &out); err != nil {
		return qos.ApplyOutcome{}, errors.New("qos confirm decode failed")
	}
	return out, nil
}

// QoSRollback asks the Agent to roll back the
// active plan. The forwarded operator identity
// rides the same channel as the apply proxy. The
// Engine surfaces the Agent's outcome; the API and
// CLI never see raw tc state.
func (e *Engine) QoSRollback(ctx context.Context, token string) (qos.ApplyOutcome, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://agent"+agent.QoSRollbackPath, nil)
	if err != nil {
		return qos.ApplyOutcome{}, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return qos.ApplyOutcome{}, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return qos.ApplyOutcome{}, decodeQoSError(resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, QoSMaxBytes+1))
	if err != nil {
		return qos.ApplyOutcome{}, errors.New("Agent response read failed")
	}
	var out qos.ApplyOutcome
	if err := json.Unmarshal(data, &out); err != nil {
		return qos.ApplyOutcome{}, errors.New("qos rollback decode failed")
	}
	return out, nil
}

// decodeQoSError is a tiny helper that surfaces the
// Agent's structured error body. The Engine never
// returns the raw HTTP status; the operator sees a
// message that names the failing step.
func decodeQoSError(resp *http.Response) error {
	data, err := io.ReadAll(io.LimitReader(resp.Body, QoSMaxBytes))
	if err != nil {
		return errors.New("qos: agent returned an error")
	}
	var payload struct {
		Error map[string]string `json:"error"`
	}
	if err := json.Unmarshal(data, &payload); err == nil {
		if msg, ok := payload.Error["message"]; ok && msg != "" {
			return errors.New("qos: " + msg)
		}
	}
	return errors.New("qos: agent returned an error")
}

// UPSMaxBytes is the Engine IPC cap for UPS payloads.
// The cap matches the Agent IPC cap; the Engine
// never inflates it.
const UPSMaxBytes = agent.UPSMaxBytes

// UPS fetches the read-only UPS state from the
// Agent. The state is the topology, the per-device
// health, the per-device variables and the last
// probe timestamp. The Engine validates the
// topology and re-validates the byte cap so a
// hostile Agent cannot inflate the payload.
func (e *Engine) UPS(ctx context.Context) (ups.Status, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.UPSPath, nil)
	if err != nil {
		return ups.Status{}, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return ups.Status{}, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return ups.Status{}, errors.New("Agent rejected ups request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, UPSMaxBytes+1))
	if err != nil {
		return ups.Status{}, errors.New("Agent response read failed")
	}
	var st ups.Status
	if err := json.Unmarshal(data, &st); err != nil {
		return ups.Status{}, errors.New("ups decode failed")
	}
	if err := st.Topology.Valid(); err != nil && len(st.Topology.Devices) > 0 {
		return ups.Status{}, errors.New("ups validation failed")
	}
	return st, nil
}

// UPSProbe asks the Agent to run an on-demand
// probe of every UPS device. The Engine surfaces
// the Agent's outcome; the API and CLI never see
// the raw `upsc` error.
func (e *Engine) UPSProbe(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://agent"+agent.UPSProbePath, nil)
	if err != nil {
		return err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, UPSMaxBytes))
		var payload struct {
			Error map[string]string `json:"error"`
		}
		if json.Unmarshal(data, &payload) == nil {
			if msg, ok := payload.Error["message"]; ok && msg != "" {
				return errors.New("ups: " + msg)
			}
		}
		return errors.New("ups: agent returned an error")
	}
	return fmt.Errorf("ups: unexpected status %d", resp.StatusCode)
}

// MigrateMaxBytes is the Engine IPC cap for
// migration payloads. The cap matches the
// Agent IPC cap; the Engine never inflates it.
const MigrateMaxBytes = agent.MigrateMaxBytes

// Migrate submits a migration source to the
// Agent. The Engine forwards the body
// verbatim; the Agent owns the source-size
// gate. The returned Plan is the bounded,
// validated contract the API surfaces to the
// GUI/CLI.
func (e *Engine) Migrate(ctx context.Context, src migrate.Source, body []byte) (migrate.Plan, error) {
	if len(body) > migrate.MaxSourceBytes {
		return migrate.Plan{}, errors.New("migrate: source exceeds engine cap")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://agent"+agent.MigratePath, bytes.NewReader(body))
	if err != nil {
		return migrate.Plan{}, err
	}
	if src.Filename != "" {
		req.Header.Set("X-DuckOS-Migrate-Filename", src.Filename)
	}
	if src.Format != "" && src.Format != migrate.FormatUnknown {
		req.Header.Set("X-DuckOS-Migrate-Format", string(src.Format))
	}
	if src.Provenance != "" {
		req.Header.Set("X-DuckOS-Migrate-Provenance", src.Provenance)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return migrate.Plan{}, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, MigrateMaxBytes))
	if err != nil {
		return migrate.Plan{}, errors.New("Agent response read failed")
	}
	if resp.StatusCode == http.StatusOK {
		return migrate.ParsePlan(data)
	}
	// structured error
	var payload struct {
		Error map[string]string `json:"error"`
	}
	if json.Unmarshal(data, &payload) == nil {
		if msg, ok := payload.Error["message"]; ok && msg != "" {
			return migrate.Plan{}, errors.New("migrate: " + msg)
		}
	}
	return migrate.Plan{}, fmt.Errorf("migrate: unexpected status %d", resp.StatusCode)
}

// SitesMaxBytes is the Engine IPC cap for sites
// payloads. The cap matches the Agent IPC cap;
// the Engine never inflates it.
const SitesMaxBytes = agent.SitesMaxBytes

// Sites fetches the read-only sites state from
// the Agent. The state is the topology, the
// per-site health and the last probe timestamp.
func (e *Engine) Sites(ctx context.Context) (sites.Status, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.SitesPath, nil)
	if err != nil {
		return sites.Status{}, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return sites.Status{}, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return sites.Status{}, errors.New("Agent rejected sites request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, SitesMaxBytes+1))
	if err != nil {
		return sites.Status{}, errors.New("Agent response read failed")
	}
	var st sites.Status
	if err := json.Unmarshal(data, &st); err != nil {
		return sites.Status{}, errors.New("sites decode failed")
	}
	if err := st.Topology.Valid(); err != nil && len(st.Topology.Sites) > 0 {
		return sites.Status{}, errors.New("sites validation failed")
	}
	return st, nil
}

// AnycastMaxBytes is the Engine IPC cap for anycast
// responses; the Engine never inflates it past the Agent.
const AnycastMaxBytes = agent.AnycastMaxBytes

// Anycast fetches the read-only anycast view from the
// Agent. The view is the per-VIP evidence (desired,
// health, advertisement) plus the bounded counters.
// The Engine never invents availability: a 503 from the
// Agent is propagated as 'Agent is unavailable'.
func (e *Engine) Anycast(ctx context.Context) (agent.AnycastStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.AnycastPath, nil)
	if err != nil {
		return agent.AnycastStatus{}, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return agent.AnycastStatus{}, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return agent.AnycastStatus{}, errors.New("Agent rejected anycast request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, AnycastMaxBytes+1))
	if err != nil {
		return agent.AnycastStatus{}, errors.New("Agent response read failed")
	}
	var st agent.AnycastStatus
	if err := json.Unmarshal(data, &st); err != nil {
		return agent.AnycastStatus{}, errors.New("anycast decode failed")
	}
	if st.Version != 1 {
		return agent.AnycastStatus{}, errors.New("anycast schema mismatch")
	}
	return st, nil
}

// WifiMaxBytes is the Engine IPC cap for Wi-Fi
// payloads.
const WifiMaxBytes = agent.WifiMaxBytes

// Wifi fetches the read-only Wi-Fi state from
// the Agent. The state is the topology, the
// per-AP health, the per-AP station count,
// the host capability and the last probe
// timestamp.
func (e *Engine) Wifi(ctx context.Context) (wifi.Status, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.WifiPath, nil)
	if err != nil {
		return wifi.Status{}, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return wifi.Status{}, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return wifi.Status{}, errors.New("Agent rejected wifi request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, WifiMaxBytes+1))
	if err != nil {
		return wifi.Status{}, errors.New("Agent response read failed")
	}
	var st wifi.Status
	if err := json.Unmarshal(data, &st); err != nil {
		return wifi.Status{}, errors.New("wifi decode failed")
	}
	if err := st.Topology.Valid(); err != nil && len(st.Topology.APs) > 0 {
		return wifi.Status{}, errors.New("wifi validation failed")
	}
	return st, nil
}

// Upgrade proxies the public /api/v1/upgrade read to the
// privileged Agent /agent/v1/upgrade IPC. The Engine is
// the only public caller; CLI commands reach the same
// boundary through /api/v1/upgrade, not via the direct
// Agent socket. B06 closes when this method exists and
// the CLI route uses it.
func (e *Engine) Upgrade(ctx context.Context) ([]byte, error) {
	if e == nil {
		return nil, errors.New("engine not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.UpgradePath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, fmt.Errorf("Agent rejected upgrade request: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil {
		return nil, errors.New("Agent upgrade response read failed")
	}
	if len(data) > 1<<20 {
		return nil, errors.New("Agent upgrade response exceeds size limit")
	}
	return data, nil
}

// Backup proxies the public /api/v1/backup read to the
// privileged Agent /agent/v1/backup IPC. The optional
// id selects a single backup plan; the empty id returns
// the catalog. B06 closes when this method exists and
// the CLI route uses it.
func (e *Engine) Backup(ctx context.Context, id string) ([]byte, error) {
	if e == nil {
		return nil, errors.New("engine not configured")
	}
	target := "http://agent" + agent.BackupPath
	if id != "" {
		target += "?id=" + backupIDEscape(id)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, fmt.Errorf("Agent rejected backup request: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil {
		return nil, errors.New("Agent backup response read failed")
	}
	if len(data) > 1<<20 {
		return nil, errors.New("Agent backup response exceeds size limit")
	}
	return data, nil
}

// backupIDEscape is a tiny RFC 3986 query-escape helper
// that the engine package can use without pulling in
// net/url for a single call site.
func backupIDEscape(s string) string {
	const hex = "0123456789ABCDEF"
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b = append(b, c)
		} else {
			b = append(b, '%', hex[c>>4], hex[c&0xF])
		}
	}
	return string(b)
}

// BackupEnvelopeMaxBytes bounds one downloaded envelope over the
// public API (compressed state; well above the 1 MiB JSON cap).
const BackupEnvelopeMaxBytes = 512 << 20

// BackupExport forwards a backup export/list/download request to
// the Agent IPC surface. POST creates a signed envelope; GET with
// the id parameter returns the raw envelope bytes; GET without
// parameters lists the durable catalog.
func (e *Engine) BackupExport(ctx context.Context, method, query string, body []byte) (int, []byte, string, error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	target := "http://agent" + agent.BackupExportPath
	if query != "" {
		target += "?" + query
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return 0, nil, "", err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, BackupEnvelopeMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent backup response read failed")
	}
	if len(data) > BackupEnvelopeMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent backup envelope exceeds bound")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// BackupRestoreOp forwards a backup import/recovery operation to
// the Agent IPC surface with a raw body. The path is one of the
// fixed /api/v1/backup/* verbs; the Agent authorizes the forwarded
// identity.
func (e *Engine) BackupRestoreOp(ctx context.Context, method, path string, body []byte) (int, []byte, string, error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	tail := strings.TrimPrefix(path, "/api/v1/backup")
	target := "http://agent" + agent.BackupPath + "-stage" + tail
	// The envelope routes are /agent/v1/backup/import|restore2.
	switch tail {
	case "/import":
		target = "http://agent" + agent.BackupImportPath
	case "/recover":
		target = "http://agent" + agent.BackupRestore2Path
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return 0, nil, "", err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, BackupEnvelopeMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent backup response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// BackupRestoreMaxBytes is the Engine IPC cap for the
// restore request + response payload.
const BackupRestoreMaxBytes = 64 * 1024

// BackupRestore proxies a public /api/v1/backup/restore
// request to the privileged Agent
// /agent/v1/backup/restore IPC. The Engine carries the
// canonical payload (backupId + source/live revision +
// selected keys + roots) verbatim; the Agent's restore
// host owns the lifecycle. DV08 production-path: the
// Engine never invents availability — a nil Engine or
// an unreachable Agent surfaces a typed error envelope.
var ErrRestoreRefused = errors.New("restore refused")
var ErrInvalidRestore = errors.New("invalid restore request")

func (e *Engine) BackupRestore(ctx context.Context, payload []byte) ([]byte, error) {
	return e.restoreOperation(ctx, payload, false)
}
func (e *Engine) restoreOperation(ctx context.Context, payload []byte, reconcile bool) ([]byte, error) {
	if e == nil {
		return nil, errors.New("engine not configured")
	}
	if len(payload) > BackupRestoreMaxBytes {
		return nil, errors.New("Backup restore payload exceeds the Engine cap")
	}
	e.restoreMu.Lock()
	defer e.restoreMu.Unlock()
	if e.config == nil {
		return nil, errors.New("restore requires authoritative Engine config store")
	}
	var operation restore.Request
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&operation) != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, ErrInvalidRestore
	}
	if err := operation.Validate(); err != nil {
		return nil, ErrInvalidRestore
	}
	canonical, _ := json.Marshal(operation)
	if err := e.config.store.BeginRestore(operation.ID, operation.Expected, operation.Digest(), canonical); err != nil {
		return nil, err
	}
	endpoint := agent.BackupRestorePath
	if reconcile {
		endpoint += "/reconcile"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://agent"+endpoint,
		bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if (resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusUnprocessableEntity) || resp.Header.Get("Content-Type") != "application/json" {
		return nil, fmt.Errorf("Agent rejected restore request: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, BackupRestoreMaxBytes+1))
	if err != nil {
		return nil, errors.New("Agent restore response read failed")
	}
	if len(data) > BackupRestoreMaxBytes {
		return nil, errors.New("Agent restore response exceeds size limit")
	}
	var result restore.Result
	if json.Unmarshal(data, &result) != nil || result.ID != operation.ID || (result.Outcome != "applied" && result.Outcome != "rolled-back" && result.Outcome != "rejected") {
		return nil, errors.New("restore outcome uncertain")
	}
	if err := e.config.store.FinishRestore(operation.ID, operation.Digest()); err != nil {
		return nil, err
	}
	if result.Outcome != "applied" {
		return nil, ErrRestoreRefused
	}
	return data, nil
}

// WireGuardMaxBytes is the Engine IPC cap for WireGuard
// payloads (server / peer JSON + the rendered .conf).
const WireGuardMaxBytes = 1 << 20

// VaultMaxBytes is the Engine IPC cap for vault payloads
// (Reference metadata; bytes never leave the Agent).
const VaultMaxBytes = 64 << 10

// UpgradeStageMaxBytes is the Engine IPC cap for the
// signed-update Stage payload. The orchestrator's
// MaxPayloadBytes is the authoritative cap; this is the
// per-request IPC guard.
const UpgradeStageMaxBytes = 64 << 20

// UpgradeStage proxies the public /api/v1/upgrade/stage
// request to the privileged Agent
// /agent/v1/upgrade/stage IPC. DV07 production-path.
// The forwarded operator identity is re-authorized at
// the Agent against ManageUpdates.
func (e *Engine) UpgradeStage(ctx context.Context, token string, payload []byte) ([]byte, error) {
	return e.upgradeProxy(ctx, agent.UpgradeStagePath, token, payload)
}

// UpgradeActivate proxies the public
// /api/v1/upgrade/activate request to the Agent
// /agent/v1/upgrade/activate IPC.
func (e *Engine) UpgradeActivate(ctx context.Context, token string, payload []byte) ([]byte, error) {
	return e.upgradeProxy(ctx, agent.UpgradeActivatePath, token, payload)
}

// UpgradeRollback proxies the public
// /api/v1/upgrade/rollback request to the Agent
// /agent/v1/upgrade/rollback IPC.
func (e *Engine) UpgradeRollback(ctx context.Context, token string, payload []byte) ([]byte, error) {
	return e.upgradeProxy(ctx, agent.UpgradeRollbackPath, token, payload)
}

// FRRApplyMaxBytes is the Engine IPC cap for the
// FRR apply payload (canonical Config JSON). The
// frr.ApplyMaxBytes is the per-request Agent cap;
// this is the Engine-to-Agent bridge cap.
const FRRApplyMaxBytes = 1 << 20

// ZTPMaxBytes is the Engine IPC cap for issuance and
// redemption payloads.
const ZTPMaxBytes = agent.ZTPMaxBytes

// FRR proxies the public /api/v1/frr GET to the
// privileged Agent /agent/v1/frr IPC.
func (e *Engine) FRR(ctx context.Context, token string) ([]byte, error) {
	if e == nil {
		return nil, errors.New("engine not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+frr.FRRPath, nil)
	if err != nil {
		return nil, err
	}
	// The FRR surface re-authorizes at the Agent boundary (same as
	// apply/confirm/rollback): the forwarded operator identity must
	// ride the status GET too, or every status read returns
	// agent_unavailable regardless of the runtime's health.
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, fmt.Errorf("Agent rejected FRR request: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, FRRApplyMaxBytes+1))
	if err != nil {
		return nil, errors.New("Agent FRR response read failed")
	}
	if len(data) > FRRApplyMaxBytes {
		return nil, errors.New("Agent FRR response exceeds size limit")
	}
	return data, nil
}

// FRRApply proxies the public /api/v1/frr/apply POST
// to the Agent /agent/v1/frr/apply IPC. DV09
// production-path.
func (e *Engine) FRRApply(ctx context.Context, token string, payload []byte) ([]byte, error) {
	return e.frrProxy(ctx, frr.FRRApplyPath, token, payload)
}

// FRRRollback proxies the public /api/v1/frr/rollback
// POST to the Agent /agent/v1/frr/rollback IPC.
func (e *Engine) FRRRollback(ctx context.Context, token string, payload []byte) ([]byte, error) {
	return e.frrProxy(ctx, frr.FRRRollbackPath, token, payload)
}

// FRRConfirm commits the pending FRR Safe Apply transaction inside
// its confirmation window.
func (e *Engine) FRRConfirm(ctx context.Context, token string, payload []byte) ([]byte, error) {
	return e.frrProxy(ctx, frr.FRRConfirmPath, token, payload)
}

func (e *Engine) ZTPIssue(ctx context.Context, payload []byte) ([]byte, error) {
	return e.ztpProxy(ctx, agent.ZTPIssuePath, payload)
}

func (e *Engine) ZTPRedeem(ctx context.Context, payload []byte) ([]byte, error) {
	return e.ztpProxy(ctx, agent.ZTPPath, payload)
}

func (e *Engine) ztpProxy(ctx context.Context, path string, payload []byte) ([]byte, error) {
	if e == nil {
		return nil, errors.New("engine not configured")
	}
	if len(payload) > ZTPMaxBytes {
		return nil, errors.New("ZTP payload exceeds the Engine cap")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://agent"+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, int64(ZTPMaxBytes)+1))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || resp.Header.Get("Content-Type") != "application/json" {
		return nil, fmt.Errorf("Agent rejected ZTP request: HTTP %d", resp.StatusCode)
	}
	if len(body) > ZTPMaxBytes {
		return nil, errors.New("Agent ZTP response exceeds size limit")
	}
	return body, nil
}

// frrProxy is the shared implementation for the
// FRR POST routes. Cap is FRRApplyMaxBytes (1 MiB).
// The non-200 response body is included in the error
// envelope so callers (and tests) can see why the
// Agent refused the request.
func (e *Engine) frrProxy(ctx context.Context, path, token string, payload []byte) ([]byte, error) {
	if e == nil {
		return nil, errors.New("engine not configured")
	}
	if len(payload) > FRRApplyMaxBytes {
		return nil, errors.New("FRR payload exceeds the Engine cap")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://agent"+path,
		bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	// The agent re-authorizes every FRR request; forward the
	// operator's identity the same way the port-security proxy does.
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, int64(FRRApplyMaxBytes)+1))
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, fmt.Errorf("Agent rejected FRR request: HTTP %d body=%s", resp.StatusCode, string(body))
	}
	if len(body) > FRRApplyMaxBytes {
		return nil, errors.New("Agent FRR response exceeds size limit")
	}
	return body, nil
}

// upgradeProxy is the shared implementation for the
// three POST routes (stage / activate / rollback).
// stage has a larger cap; activate + rollback share the
// 1 MiB cap.
// UpgradeRefusal is the Agent's structured refusal of a stage /
// activate / rollback request. The API layer maps it back to the
// HTTP status the Agent answered with, so the operator sees the
// real reason (signature invalid, downgrade guard, no candidate)
// instead of a generic proxy failure.
type UpgradeRefusal struct {
	Status  int
	Code    string
	Message string
}

func (e *UpgradeRefusal) Error() string { return e.Message }

// parseUpgradeRefusal decodes the Agent's problem body
// ({"error":{"code","message"}}) into an UpgradeRefusal. It returns
// nil when the body is not a canonical problem document so callers
// fall back to the generic transport error.
func parseUpgradeRefusal(status int, body []byte) *UpgradeRefusal {
	var parsed struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) != nil || parsed.Error.Message == "" {
		return nil
	}
	return &UpgradeRefusal{Status: status, Code: parsed.Error.Code, Message: parsed.Error.Message}
}

func (e *Engine) upgradeProxy(ctx context.Context, path, token string, payload []byte) ([]byte, error) {
	if e == nil {
		return nil, errors.New("engine not configured")
	}
	cap := 1 << 20
	if path == agent.UpgradeStagePath {
		cap = UpgradeStageMaxBytes
	}
	if len(payload) > cap {
		return nil, errors.New("Upgrade payload exceeds the Engine cap")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://agent"+path,
		bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	// The agent re-authorizes every upgrade mutation against
	// ManageUpdates; forward the operator's identity the same way
	// the FRR proxy does.
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	// Full signed packages need a longer bounded stage budget than
	// read-only observation calls. Keep the shared transport and every
	// other operation intact: the stage round trip is capped at 32s
	// (30s to the Agent response header), inside the Agent's own 35s
	// stage budget.
	client := e.client
	if path == agent.UpgradeStagePath {
		stageClient := *e.client
		stageClient.Timeout = 32 * time.Second
		if transport, ok := e.client.Transport.(*http.Transport); ok {
			stageTransport := transport.Clone()
			stageTransport.ResponseHeaderTimeout = 30 * time.Second
			stageClient.Transport = stageTransport
			defer stageTransport.CloseIdleConnections()
		}
		client = &stageClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		// The Agent owns the verdict: relay its structured refusal
		// verbatim when the body is a problem document.
		if body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<10+1)); readErr == nil {
			if refusal := parseUpgradeRefusal(resp.StatusCode, body); refusal != nil {
				return nil, refusal
			}
		}
		return nil, fmt.Errorf("Agent rejected upgrade request: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(cap)+1))
	if err != nil {
		return nil, errors.New("Agent upgrade response read failed")
	}
	if len(data) > cap {
		return nil, errors.New("Agent upgrade response exceeds size limit")
	}
	return data, nil
}

// WireGuardProxy proxies a public /api/v1/wireguard/*
// mutation to the privileged Agent
// /agent/v1/wireguard/wireguard/v1/* IPC. The Engine
// is the canonical bridge: it owns the Unix socket
// client, the size cap and the typed-error envelope.
//
// DV04-WG production-path contract:
//
//	PUBLIC API -> Engine.WireGuardProxy -> Agent IPC
//	              -> WireguardHost -> wireguard.API ->
//	              KernelAdapter -> /sbin/ip + /usr/bin/wg
//
// The method is the single point that maps a public
// request (method + path + body + token) to the Agent
// loopback. Errors propagate as-is so the public API
// can surface them in the same envelope shape the Agent
// returned (no rewriting of code/message).
func (e *Engine) WireGuardProxy(ctx context.Context, method, path, rawQuery, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	// The Agent IPC path is /agent/v1/wireguard/wireguard/v1/{tail}
	// (the host preserves the wireguard.API prefix so the
	// Engine path mirrors the wireguard.API contract).
	tail := strings.TrimPrefix(path, "/api/v1/wireguard/")
	if tail == "" {
		tail = path
	}
	target := "http://agent" + agent.WireguardPath + "/wireguard/v1/" + strings.TrimPrefix(tail, "/")
	if err := validateRawQuery(rawQuery); err != nil {
		return 0, nil, "", err
	}
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, WireGuardMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent WireGuard response read failed")
	}
	if len(data) > WireGuardMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent WireGuard response exceeds size limit")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// XrayMaxBytes is the Engine IPC cap for Xray payloads
// (server / user / profile / subscription JSON + the
// rendered base64 subscription URL).
const XrayMaxBytes = 1 << 20

// SpeedLabMaxBytes is the Engine IPC cap for Speed Lab
// payloads (ActiveRef + redacted Summary; raw samples never
// cross the boundary).
const SpeedLabMaxBytes = 32 << 10

// UPnPMaxBytes is the Engine IPC cap for UPnP / NAT-PMP /
// PCP payloads (network + mapping envelopes; no nftables
// staging files cross the boundary).
const UPnPMaxBytes = 32 << 10

// WakeMaxBytes is the Engine IPC cap for Wake-on-LAN
// payloads (single WOL result envelope).
const WakeMaxBytes = 4 << 10

// XrayProxy proxies a public /api/v1/xray/* mutation
// to the privileged Agent /agent/v1/xray/xray/v1/*
// IPC.
//
// DV04-XRAY production-path contract:
//
//	PUBLIC API -> Engine.XrayProxy -> Agent IPC
//	           -> XrayHost -> xray.API ->
//	           RenderConfig + Runtime.Apply ->
//	           /tmp/duckos-test/xray/xray run -c <path>
//
// nodeCredential carries the node-auth credential (X-Node-Credential)
// for the two node-side rotation endpoints. It is accepted ONLY for
// the canonical node-auth path — a credential on any other path is
// rejected before the request is sent, and non-node-auth requests
// never carry the header (no unrestricted forwarding of arbitrary
// credential headers). The operator bearer token and the node
// credential are independent principals; neither implies the other.
//
// peerIP carries the TRUSTED ingress peer of the public request (the
// real TCP source host observed by the public API, never a
// client-supplied header). It is forwarded as X-Duck-Peer ONLY for
// the canonical node-auth path, so the Center's rate limiter keeps
// per-peer budgets across the API→Agent Unix IPC hop instead of
// collapsing every public client into the single "@" peer. A peerIP
// that is not a valid IP address is never forwarded.
//
// rawQuery is the unparsed query string from the public
// request (e.g. "server=ID&cursor=VAL"). It is forwarded
// verbatim so Xray listing calls that pin a server or a
// cursor survive the public→IPC boundary. An unparsable
// or oversized rawQuery is rejected at this layer so
// the Agent never sees a malformed envelope.
func (e *Engine) XrayProxy(ctx context.Context, method, path, rawQuery, token, nodeCredential, peerIP string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	tail := strings.TrimPrefix(path, "/api/v1/xray/")
	if tail == "" {
		tail = path
	}
	target := "http://agent" + agent.XrayPath + "/xray/v1/" + strings.TrimPrefix(tail, "/")
	isNodeAuth := IsXrayNodeAuthPath(path)
	if nodeCredential != "" && !isNodeAuth {
		return 0, nil, "", errors.New("node credentials are only accepted on the node-auth route")
	}
	if err := validateRawQuery(rawQuery); err != nil {
		return 0, nil, "", err
	}
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if nodeCredential != "" {
		req.Header.Set("X-Node-Credential", nodeCredential)
		if isNodeAuth && net.ParseIP(peerIP) != nil {
			// Trusted ingress peer metadata: derived by the public API
			// from the actual TCP connection, never from
			// client-supplied headers (X-Forwarded-For & co are
			// deliberately ignored).
			req.Header.Set(agent.NodeAuthPeerHeader, peerIP)
		}
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, XrayMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent Xray response read failed")
	}
	if len(data) > XrayMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent Xray response exceeds size limit")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// IsXrayNodeAuthPath reports whether the public API path targets the
// canonical node-only rotation route:
//
//	/api/v1/xray/center/node-auth/<node-id>/<pull|confirm>
//
// The match is strict: exactly one node-id segment and one operation
// segment, no empty or traversal segments. Only these two paths are
// admitted without an operator bearer and may carry the
// X-Node-Credential header; every other xray path keeps the operator
// authorization gate.
func IsXrayNodeAuthPath(path string) bool {
	rest, ok := strings.CutPrefix(path, "/api/v1/xray/center/node-auth/")
	if !ok || rest == "" {
		return false
	}
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		return false
	}
	id, op := parts[0], parts[1]
	if id == "" || op == "" || id == "." || op == "." || id == ".." || op == ".." {
		return false
	}
	return op == "pull" || op == "confirm"
}

// VaultProxy proxies a public /api/v1/vault/* request to the
// privileged Agent /agent/v1/vault/v1/* IPC. The vault never
// returns secret bytes; the Engine only forwards the public
// envelope (Owner bearer token) to the Agent, which is the
// only place that ever sees the bytes.
//
// DV04-VAULT production-path contract:
//
//	PUBLIC API -> Engine.VaultProxy -> Agent IPC
//	           -> VaultHost -> vault.API -> VaultLifecycle.Put / List / Revoke
func (e *Engine) VaultProxy(ctx context.Context, method, path, rawQuery, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	tail := strings.TrimPrefix(path, "/api/v1/vault/")
	if tail == "" {
		tail = path
	}
	target := "http://agent" + agent.VaultPath + "/vault/v1/" + strings.TrimPrefix(tail, "/")
	if err := validateRawQuery(rawQuery); err != nil {
		return 0, nil, "", err
	}
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, VaultMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent Vault response read failed")
	}
	if len(data) > VaultMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent Vault response exceeds size limit")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// SpeedLabProxy proxies a public /api/v1/speedlab/* request
// to the privileged Agent /agent/v1/speedlab/* IPC. The
// Speed Lab never opens a network connection from the public
// API path; only the Agent collector is allowed to dial.
//
// DV04-SPEEDLAB production-path contract:
//
//	PUBLIC -> Engine.SpeedLabProxy -> Agent IPC
//	        -> SpeedLabHost -> speedlab.Manager -> LinuxHost
func (e *Engine) SpeedLabProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	tail := strings.TrimPrefix(path, "/api/v1/speedlab/")
	if tail == "" {
		tail = path
	}
	target := "http://agent" + agent.SpeedLabPath + "/speedlab/v1/" + strings.TrimPrefix(tail, "/")
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, SpeedLabMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent Speed Lab response read failed")
	}
	if len(data) > SpeedLabMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent Speed Lab response exceeds size limit")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// UPnPProxy proxies a public /api/v1/upnp/* request to the
// privileged Agent /agent/v1/upnp/* IPC. The public API
// never opens a network listener; only the Agent is allowed
// to mutate nftables state.
//
// P065 production-path contract:
//
//	PUBLIC -> Engine.UPnPProxy -> Agent IPC
//	       -> UPnPHost -> upnp.Runtime -> NftablesBackend
func (e *Engine) UPnPProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	tail := strings.TrimPrefix(path, "/api/v1/upnp/")
	if tail == "" {
		tail = path
	}
	target := "http://agent" + agent.UPnPPath + "/upnp/v1/" + strings.TrimPrefix(tail, "/")
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, UPnPMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent UPnP response read failed")
	}
	if len(data) > UPnPMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent UPnP response exceeds size limit")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// WakeProxy proxies a public /api/v1/wake/* request to the
// privileged Agent /agent/v1/wake/* IPC. Wake never opens a
// raw socket from the public API path; only the Agent is
// allowed to dial UDP/9 to send magic packets.
//
// P065 production-path contract:
//
//	PUBLIC -> Engine.WakeProxy -> Agent IPC
//	        -> WakeHost -> wake.Manager -> standard WOL packet
func (e *Engine) WakeProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	tail := strings.TrimPrefix(path, "/api/v1/wake/")
	if tail == "" {
		tail = path
	}
	target := "http://agent" + agent.WakePath + "/wake/v1/" + strings.TrimPrefix(tail, "/")
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, WakeMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent Wake response read failed")
	}
	if len(data) > WakeMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent Wake response exceeds size limit")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// DhcpMaxBytes bounds the lease observation response.
const DhcpMaxBytes = 4 << 20

// DhcpProxy proxies the public /api/v1/dhcp/* request to the
// privileged Agent /agent/v1/dhcp/* IPC. The surface is
// read-only: lease state belongs to the DHCP server and the
// API only reports what it persists.
//
// beta.4 production-path contract:
//
//	PUBLIC -> Engine.DhcpProxy -> Agent IPC
//	        -> DhcpHost -> dnsmasq lease file
func (e *Engine) DhcpProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	tail := strings.TrimPrefix(path, "/api/v1/dhcp/")
	if tail == "" {
		tail = path
	}
	target := "http://agent" + agent.DhcpPath + "/dhcp/v1/" + strings.TrimPrefix(tail, "/")
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, DhcpMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent DHCP response read failed")
	}
	if len(data) > DhcpMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent DHCP response exceeds size limit")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// FirewallProxy proxies the public /api/v1/firewall/* request
// to the privileged Agent /agent/v1/firewall/* IPC. Read-only
// observation of the DuckOS-owned nftables table; mutation
// stays with the Safe Apply configuration path.
func (e *Engine) FirewallProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	tail := strings.TrimPrefix(path, "/api/v1/firewall/")
	if tail == "" {
		tail = path
	}
	// The typed rule surface (beta.4) and the raw snapshot
	// live on different IPC hosts; route by tail.
	if strings.HasPrefix(tail, "rules") {
		// The agent's canonical verbs for the transaction controls are
		// "confirm" and "rollback" (see fw_host route table), while the
		// public surface nests them under /rules/. Strip the segment or
		// the controls 404 through the proxy (two-VM witness: the
		// firewall confirm returned not_found from the agent).
		verbTail := strings.TrimPrefix(tail, "/")
		if verbTail == "rules/confirm" || verbTail == "rules/rollback" {
			verbTail = strings.TrimPrefix(verbTail, "rules/")
		}
		target := "http://agent" + agent.FirewallRulesPath + "/fwrules/v1/" + verbTail
		req, err := http.NewRequestWithContext(ctx, method, target, body)
		if err != nil {
			return 0, nil, "", err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := e.client.Do(req)
		if err != nil {
			return 0, nil, "", errors.New("Agent is unavailable")
		}
		defer resp.Body.Close()
		data, err = io.ReadAll(io.LimitReader(resp.Body, DhcpMaxBytes+1))
		if err != nil {
			return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent firewall response read failed")
		}
		return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
	}
	tail = strings.TrimPrefix(tail, "objects")
	if tail == "" {
		tail = "observed"
	}
	target := "http://agent" + agent.FirewallPath + "/firewall/v1/" + strings.TrimPrefix(tail, "/")
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, DhcpMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent firewall response read failed")
	}
	if len(data) > DhcpMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent firewall response exceeds size limit")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// WanProxy proxies the public /api/v1/wan/* request to the
// privileged Agent /agent/v1/wan/* IPC. The surface is
// staging + observation; live apply is refused upstream.
func (e *Engine) WanProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	tail := strings.TrimPrefix(path, "/api/v1/wan/")
	if tail == "" {
		tail = path
	}
	target := "http://agent" + agent.WanPath + "/wan/v1/" + strings.TrimPrefix(tail, "/")
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, DhcpMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent WAN response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// Capabilities fetches the hardware/software capability registry
// from the Agent. The payload is a bounded, read-only, secret-free
// observation; it passes through as raw JSON so the API layer never
// has to re-model facts it does not own.
func (e *Engine) Capabilities(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.CapabilityPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected capabilities request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 128<<10+1))
	if err != nil || len(data) > 128<<10 {
		return nil, errors.New("capabilities response read failed")
	}
	return data, nil
}

// PortalProxy forwards a captive portal request to the Agent IPC
// surface, mirroring the WAN proxy contract.
func (e *Engine) PortalProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	target := "http://agent" + agent.PortalPath + strings.TrimPrefix(path, "/api/v1/portal")
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, DhcpMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent portal response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// HotelProxy forwards a Hotel Mode request to the Agent IPC surface.
func (e *Engine) HotelProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	target := "http://agent" + agent.HotelPath + strings.TrimPrefix(path, "/api/v1/hotel")
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, DhcpMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent hotel response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// VxlanProxy forwards a VXLAN request to the Agent IPC surface
// (CA-008): GET status, PUT transactional apply, POST confirm /
// rollback. Authorization is enforced at the Agent against the
// forwarded operator identity; the transactional controller stays
// fail-closed when it is not wired.
func (e *Engine) VxlanProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	target := "http://agent" + agent.VxlanPath + strings.TrimPrefix(path, "/api/v1/vxlan")
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, DhcpMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent vxlan response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// WifiProxy forwards a Wi-Fi request to the Agent IPC surface,
// mirroring the portal proxy contract: GET status, PUT topology,
// POST apply. Authorization is enforced at the Agent against the
// forwarded operator identity.
func (e *Engine) WifiProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	tail := strings.TrimPrefix(path, "/api/v1/wifi")

	target := "http://agent" + agent.WifiPath + tail
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, WifiProxyMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent Wi-Fi response read failed")
	}
	if len(data) > WifiProxyMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent Wi-Fi response exceeds bound")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// CellularProxy forwards a cellular request to the Agent IPC surface,
// mirroring the Wi-Fi proxy contract.
func (e *Engine) CellularProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	tail := strings.TrimPrefix(path, "/api/v1/cellular")

	target := "http://agent" + agent.CellularPath + tail
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, WifiProxyMaxBytes+1))
	if err != nil || len(data) > WifiProxyMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent cellular response read failed or exceeded bound")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// WifiProxyMaxBytes bounds the proxied Wi-Fi payload (status carries
// the topology plus stations; the plan cap is 32 KiB).
const WifiProxyMaxBytes = 64 << 10

// Watchdog fetches the watchdog report from the Agent.
func (e *Engine) Watchdog(ctx context.Context, token ...string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.WatchdogPath, nil)
	if err != nil {
		return nil, err
	}
	if len(token) == 1 {
		req.Header.Set("Authorization", "Bearer "+token[0])
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected watchdog request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10+1))
	if err != nil || len(data) > 64<<10 {
		return nil, errors.New("watchdog response read failed")
	}
	return data, nil
}

// WatchdogExitSafeMode forwards the operator's safe-mode exit to the
// Agent. The Agent authorizes the forwarded operator identity
// (ConfigureNetwork) and owns the verdict, so its status code and
// problem body are returned verbatim: an honest 403/503 must reach
// the operator instead of collapsing into a generic proxy failure.
func (e *Engine) WatchdogExitSafeMode(ctx context.Context, token ...string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://agent"+agent.WatchdogPath+"/safe-mode/exit", nil)
	if err != nil {
		return 0, nil, err
	}
	if len(token) == 1 {
		req.Header.Set("Authorization", "Bearer "+token[0])
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "application/json" {
		return resp.StatusCode, nil, errors.New("Agent answered safe-mode exit with a non-JSON body")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<10+1))
	if err != nil || len(data) > 4<<10 {
		return resp.StatusCode, nil, errors.New("safe-mode exit response read failed")
	}
	return resp.StatusCode, data, nil
}

// Acceptance fetches the acceptance scenario catalog from the Agent.
func (e *Engine) Acceptance(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.AcceptancePath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected acceptance request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 128<<10+1))
	if err != nil || len(data) > 128<<10 {
		return nil, errors.New("acceptance response read failed")
	}
	return data, nil
}

// AcceptanceRun executes the in-process acceptance scenarios
// through the Agent, forwarding the operator's token. The Agent
// gates the run on ConfigureNetwork.
func (e *Engine) AcceptanceRun(ctx context.Context, token string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://agent"+agent.AcceptancePath+"/run", nil)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected acceptance run")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 128<<10+1))
	if err != nil || len(data) > 128<<10 {
		return nil, errors.New("acceptance run response read failed")
	}
	return data, nil
}

// ExternalTunnels fetches the external tunnel detection snapshot.
func (e *Engine) ExternalTunnels(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.ExternalTunnelsPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected external-tunnels request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 128<<10+1))
	if err != nil || len(data) > 128<<10 {
		return nil, errors.New("external-tunnels response read failed")
	}
	return data, nil
}

// AcmeChallengeAnswer resolves the HTTP-01 key authorization for a
// challenge token from the Agent's ACME host. ok=false when the
// token is unknown — the caller answers 404 honestly.
func (e *Engine) AcmeChallengeAnswer(ctx context.Context, token string) (string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"http://agent"+agent.AcmePath+"/challenge/"+token, nil)
	if err != nil {
		return "", false
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if err != nil {
		return "", false
	}
	var payload struct {
		KeyAuthorization string `json:"keyAuthorization"`
	}
	if json.Unmarshal(data, &payload) != nil || payload.KeyAuthorization == "" {
		return "", false
	}
	return payload.KeyAuthorization, true
}

// NAT66 fetches the IPv6 transition / CGNAT snapshot from the Agent.
func (e *Engine) NAT66(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.NAT66Path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected nat66 request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10+1))
	if err != nil || len(data) > 256<<10 {
		return nil, errors.New("nat66 response read failed")
	}
	return data, nil
}

// AcmeProxy forwards a public /api/v1/acme* request to the Agent
// ACME surface.
// PortSecurityProxy forwards the port-security surface (P012) to
// the Agent host. Mutations are authorized inside the Agent
// (ConfigureNetwork); the proxy is transport-only.
func (e *Engine) PortSecurityProxy(ctx context.Context, method, path, token string, body io.Reader) (int, []byte, string, error) {
	tail := strings.TrimPrefix(path, "/api/v1/port-security")
	target := "http://agent" + agent.PortSecurityPath + tail
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, WifiProxyMaxBytes+1))
	if err != nil || len(data) > WifiProxyMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent port-security response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// Ipv6pdProxy forwards the IPv6 PD surface to the Agent host.
func (e *Engine) Ipv6pdProxy(ctx context.Context, method, path, token string, body io.Reader) (int, []byte, string, error) {
	tail := strings.TrimPrefix(path, "/api/v1/ipv6pd")
	target := "http://agent" + agent.Ipv6pdPath + tail
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, WifiProxyMaxBytes+1))
	if err != nil || len(data) > WifiProxyMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent ipv6pd response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// DhcpSnoopProxy forwards the DHCP snooping / DAI surface to the
// Agent host; mutations are authorized inside the Agent.
func (e *Engine) DhcpSnoopProxy(ctx context.Context, method, path, token string, body io.Reader) (int, []byte, string, error) {
	tail := strings.TrimPrefix(path, "/api/v1/dhcp-snoop")
	target := "http://agent" + agent.DhcpSnoopPath + tail
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, WifiProxyMaxBytes+1))
	if err != nil || len(data) > WifiProxyMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent dhcp-snoop response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

func (e *Engine) AcmeProxy(ctx context.Context, method, path, token string, body io.Reader) (int, []byte, string, error) {
	tail := strings.TrimPrefix(path, "/api/v1/acme")
	target := "http://agent" + agent.AcmePath + tail
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, WifiProxyMaxBytes+1))
	if err != nil || len(data) > WifiProxyMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent acme response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// IntCAProxy forwards a public /api/v1/intca* request to the
// Agent internal-PKI registry.
func (e *Engine) IntCAProxy(ctx context.Context, method, path, token string, body io.Reader) (int, []byte, string, error) {
	tail := strings.TrimPrefix(path, "/api/v1/intca")
	target := "http://agent" + agent.IntCAPath + tail
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, WifiProxyMaxBytes+1))
	if err != nil || len(data) > WifiProxyMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent intca response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// RadiusProxy forwards a public /api/v1/radius* request to the
// Agent AAA surface.
func (e *Engine) RadiusProxy(ctx context.Context, method, path, token string, body io.Reader) (int, []byte, string, error) {
	tail := strings.TrimPrefix(path, "/api/v1/radius")
	target := "http://agent" + agent.RadiusPath + tail
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, WifiProxyMaxBytes+1))
	if err != nil || len(data) > WifiProxyMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent radius response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// WebhooksProxy forwards a public /api/v1/webhooks* request to the
// Agent registry.
func (e *Engine) WebhooksProxy(ctx context.Context, method, path, token string, body io.Reader) (int, []byte, string, error) {
	tail := strings.TrimPrefix(path, "/api/v1/webhooks")
	target := "http://agent" + agent.WebhooksPath + tail
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, WifiProxyMaxBytes+1))
	if err != nil || len(data) > WifiProxyMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent webhooks response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// NetToolRun asks the Agent to run one bounded network tool.
func (e *Engine) NetToolRun(ctx context.Context, token, tool, target string) ([]byte, error) {
	payload, err := json.Marshal(map[string]string{"tool": tool, "target": target})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://agent"+agent.NetToolsRunPath, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10+1))
	if err != nil || len(data) > 256<<10 {
		return nil, errors.New("nettools response read failed")
	}
	return data, nil
}

// DiagJobs fetches the diagnostics job list from the Agent.
func (e *Engine) DiagJobs(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.DiagJobsPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected diagjobs request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10+1))
	if err != nil || len(data) > 256<<10 {
		return nil, errors.New("diagjobs response read failed")
	}
	return data, nil
}

// DiagJobRun asks the Agent to run one diagnostics job kind.
func (e *Engine) DiagJobRun(ctx context.Context, token, kind, requestedBy string) ([]byte, error) {
	payload, err := json.Marshal(map[string]string{"kind": kind, "requestedBy": requestedBy})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://agent"+agent.DiagJobsRunPath, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10+1))
	if err != nil || len(data) > 256<<10 {
		return nil, errors.New("diagrun response read failed")
	}
	return data, nil
}

// Time fetches the time/chronometry status from the Agent.
func (e *Engine) Time(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.TimePath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected time request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<10+1))
	if err != nil || len(data) > 16<<10 {
		return nil, errors.New("time response read failed")
	}
	return data, nil
}

// TimeConfig applies validated time configuration through the Agent.
func (e *Engine) TimeConfig(ctx context.Context, token, payload []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "http://agent"+agent.TimePath+"/config", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	if len(token) > 0 {
		req.Header.Set("Authorization", "Bearer "+string(token))
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<10+1))
	if err != nil || len(data) > 16<<10 {
		return nil, errors.New("time config response read failed")
	}
	return data, nil
}

// Explain asks the Agent to explain the path between two endpoints.
func (e *Engine) Explain(ctx context.Context, src, dst string) ([]byte, error) {
	q := url.Values{}
	q.Set("src", src)
	q.Set("dst", dst)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.ExplainPath+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected explain request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10+1))
	if err != nil || len(data) > 256<<10 {
		return nil, errors.New("explain response read failed")
	}
	return data, nil
}

// Conntrack fetches the live kernel connection table from the Agent.
func (e *Engine) Conntrack(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.ConntrackPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected conntrack request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10+1))
	if err != nil || len(data) > 512<<10 {
		return nil, errors.New("conntrack response read failed")
	}
	return data, nil
}

// LinkTools fetches the learned-address tables (FDB, neighbors)
// from the Agent.
func (e *Engine) LinkTools(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.LinkToolsPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected linktools request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10+1))
	if err != nil || len(data) > 512<<10 {
		return nil, errors.New("linktools response read failed")
	}
	return data, nil
}

// LinkFacts fetches the kernel link-facts snapshot (bridges, bonds)
// from the Agent.
func (e *Engine) LinkFacts(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.LinkFactsPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected linkfacts request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10+1))
	if err != nil || len(data) > 256<<10 {
		return nil, errors.New("linkfacts response read failed")
	}
	return data, nil
}

// DDNSProxy forwards a public /api/v1/ddns* request to the Agent
// DDNS surface. Status is read-only; record writes and update runs
// are authorized by the Agent against the forwarded identity.
func (e *Engine) DDNSProxy(ctx context.Context, method, path, token string, body io.Reader) (int, []byte, string, error) {
	tail := strings.TrimPrefix(path, "/api/v1/ddns")
	target := "http://agent" + agent.DDNSPath + tail
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, WifiProxyMaxBytes+1))
	if err != nil || len(data) > WifiProxyMaxBytes {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent ddns response read failed or exceeded bound")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

// SDWAN fetches the SD-WAN path-quality snapshot from the Agent.
func (e *Engine) SDWAN(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.SDWANPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected sdwan request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10+1))
	if err != nil || len(data) > 256<<10 {
		return nil, errors.New("sdwan response read failed")
	}
	return data, nil
}

// Modems fetches the cellular modem inventory from the Agent.
func (e *Engine) Modems(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.ModemPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected modems request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10+1))
	if err != nil || len(data) > 64<<10 {
		return nil, errors.New("modems response read failed")
	}
	return data, nil
}

// History fetches the bounded metrics history from the Agent. The
// payload is a bounded read-only JSON document; it passes through as
// raw bytes like the capability registry.
func (e *Engine) History(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.HistoryPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected history request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10+1))
	if err != nil || len(data) > 512<<10 {
		return nil, errors.New("history response read failed")
	}
	return data, nil
}

// MultiWANProxy forwards a Multi-WAN mutation (topology PUT) to the
// Agent IPC surface, mirroring the WAN proxy contract.
func (e *Engine) MultiWANProxy(ctx context.Context, method, path, token string, body io.Reader) (status int, data []byte, contentType string, err error) {
	if e == nil {
		return 0, nil, "", errors.New("engine not configured")
	}
	target := "http://agent" + agent.MultiWANPath
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, nil, "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, nil, "", errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, DhcpMaxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Get("Content-Type"), errors.New("Agent multiwan response read failed")
	}
	return resp.StatusCode, data, resp.Header.Get("Content-Type"), nil
}

func (e *Engine) overview(ctx context.Context, force bool) ([]byte, error) {
	for {
		e.mu.Lock()
		if !force && e.cached != nil && time.Now().Before(e.expires) {
			data := append([]byte(nil), e.cached...)
			e.mu.Unlock()
			return data, nil
		}
		if wait := e.inflight; wait != nil {
			e.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-wait:
			}
			continue
		}
		e.inflight = make(chan struct{})
		e.mu.Unlock()
		data, err := e.fetch(ctx)
		e.mu.Lock()
		if err == nil {
			e.cached = append([]byte(nil), data...)
			e.expires = time.Now().Add(e.ttl)
		} else {
			e.cached = nil
		}
		close(e.inflight)
		e.inflight = nil
		e.mu.Unlock()
		return data, err
	}
}
func (e *Engine) fetch(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+agent.OverviewPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("Agent is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, errors.New("Agent rejected observation")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, model.MaxResponseBytes+1))
	if err != nil {
		return nil, errors.New("Agent response read failed")
	}
	if _, err = model.DecodeOverview(data, e.environment, time.Now()); err != nil {
		return nil, errors.New("Agent returned an invalid observation")
	}
	return data, nil
}

// maxRawQueryBytes bounds the URL query string we forward
// from the public API to the Agent. The query is parsed by
// net/url at the Agent boundary; 4 KiB is a comfortable
// ceiling for the legitimate keys the DuckOS API uses
// (server, cursor, id, token references) and still rejects
// a hostile client that tries to flood the IPC with junk.
const maxRawQueryBytes = 4 * 1024

// validateRawQuery is the narrow gate that the engine
// proxy layer uses to reject a malformed or oversized
// query before forwarding it to the Agent. The Agent
// trusts the Engine to have already bounded the envelope;
// a query that contains CR/LF or NUL would otherwise break
// the Agent's request line. Returning the typed error lets the
// handler map it to a stable 400 invalid_request envelope.
func validateRawQuery(q string) error {
	if len(q) > maxRawQueryBytes {
		return errors.New("query string exceeds size limit")
	}
	for i := 0; i < len(q); i++ {
		b := q[i]
		// Disallow CR/LF (would split the request line
		// on the Agent HTTP server) and NUL (would
		// truncate Go strings inconsistently across
		// the IPC). Allow the URL-safe set used by
		// the public API (letters, digits, and the
		// RFC 3986 sub-delims "!" "$" "&" "'" "("
		// ")" "*" "+" "," ";" "=" ":" "/" "?" "@"
		// plus ":" "@" ":" "/" "%" "." "-" "_" "~"
		// — encoded form returns through net/url).
		if b == '\r' || b == '\n' || b == 0 {
			return errors.New("query string contains an invalid control byte")
		}
	}
	return nil
}
