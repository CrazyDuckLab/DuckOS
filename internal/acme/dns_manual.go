// acme/dns_manual.go: the explicitly supported manual DNS-01 provider.
// The operator publishes the computed TXT record out of band (any DNS
// host), confirms the publication through the IPC surface, and the
// renewal proceeds with the real digest — the router never needs DNS
// provider credentials.
//
// Flow inside Manager.Renew: CreateTXT records the required name and
// value in a durable pending journal and returns errManualPublication;
// the renewal surfaces the pending record through the registry; the
// operator publishes it and confirms via ConfirmPublished, which marks
// the record published so the next Renew attempt passes CreateTXT and
// runs the challenge to completion. The pending journal is cleaned on
// DeleteTXT (every exit path).
package acme

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/privatefile"
)

// ErrManualPublication marks the pause point: the TXT record must be
// published by the operator before the challenge can be triggered.
var ErrManualPublication = errors.New("acme: manual DNS-01 publication required")

// ManualPending is one pending TXT record.
type ManualPending struct {
	Name      string    `json:"name"`
	Value     string    `json:"value"`
	Domain    string    `json:"domain"`
	CreatedAt time.Time `json:"createdAt"`
	Published bool      `json:"published"`
}

// ManualDNSProvider is the credential-free DNS-01 provider.
type ManualDNSProvider struct {
	mu   sync.Mutex
	path string // pending journal (0600, privatefile)
}

// NewManualDNSProvider wires the provider over a private directory.
func NewManualDNSProvider(dir string) *ManualDNSProvider {
	return &ManualDNSProvider{path: filepath.Join(dir, "dns-manual-pending.json")}
}

func (p *ManualDNSProvider) Name() string { return "manual" }

func (p *ManualDNSProvider) load() map[string]ManualPending {
	out := map[string]ManualPending{}
	raw, err := privateRead(p.path, 64<<10)
	if err != nil {
		return out
	}
	var pendings map[string]ManualPending
	if json.Unmarshal(raw, &pendings) == nil {
		return pendings
	}
	return out
}

func (p *ManualDNSProvider) saveLocked(pendings map[string]ManualPending) error {
	data, err := json.Marshal(pendings)
	if err != nil {
		return err
	}
	return privateWrite(p.path, data, 64<<10)
}

// CreateTXT journals the required record. Publication is the
// operator's action; the renewal flow pauses here.
func (p *ManualDNSProvider) CreateTXT(name, value string, ttl int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pendings := p.load()
	key := pendingKey(name, value)
	if cur, ok := pendings[key]; ok && cur.Published {
		// The operator already published this exact record for a
		// previous attempt: the challenge can proceed.
		return nil
	}
	pendings[key] = ManualPending{Name: name, Value: value, CreatedAt: time.Now().UTC()}
	if err := p.saveLocked(pendings); err != nil {
		return err
	}
	return ErrManualPublication
}

// DeleteTXT cleans the journal entry (the manager calls it on every
// exit path).
func (p *ManualDNSProvider) DeleteTXT(name, value string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pendings := p.load()
	delete(pendings, pendingKey(name, value))
	return p.saveLocked(pendings)
}

// Pending lists the records awaiting (or confirmed for) publication.
func (p *ManualDNSProvider) Pending() []ManualPending {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]ManualPending, 0, len(pendingsValues(p.load())))
	for _, v := range pendingsValues(p.load()) {
		out = append(out, v)
	}
	return out
}

// ConfirmPublished marks the record (by name+value or name only) as
// published by the operator.
func (p *ManualDNSProvider) ConfirmPublished(name, value string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pendings := p.load()
	matched := false
	for key, cur := range pendings {
		if cur.Name != name {
			continue
		}
		if value != "" && cur.Value != value {
			continue
		}
		cur.Published = true
		pendings[key] = cur
		matched = true
	}
	if !matched {
		return fmt.Errorf("acme: no pending DNS-01 record for %s", name)
	}
	return p.saveLocked(pendings)
}

func pendingKey(name, value string) string {
	return strings.TrimSpace(name) + "|" + strings.TrimSpace(value)
}

func pendingsValues(m map[string]ManualPending) []ManualPending {
	out := make([]ManualPending, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// The pending journal is a private document: 0600, no symlinks, bounded.
func privateRead(path string, limit int) ([]byte, error) {
	return privatefile.Read(path, limit)
}

func privateWrite(path string, data []byte, limit int) error {
	return privatefile.Write(path, data, limit)
}
