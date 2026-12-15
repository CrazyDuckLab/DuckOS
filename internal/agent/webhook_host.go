// agent/webhook_host.go: the signed-webhook registry. The secpolicy
// model (Webhook, Add/All) existed; nothing exposed it. The host
// serves the bounded registry over IPC and admits validated adds
// through ConfigureNetwork. Delivery (the actual outbound POSTs) is
// NOT implemented in V1 — the page and this surface state that
// honestly instead of implying deliveries fire.
package agent

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/secpolicy"
)

// WebhooksPath is the Agent IPC route for the webhook registry.
const WebhooksPath = "/agent/v1/webhooks"

// webhookJournal is the persisted registry.
type webhookJournal struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Webhooks      []secpolicy.Webhook `json:"webhooks"`
}

const webhookJournalSchema = 1

// WebhookHost owns the webhook registry.
type WebhookHost struct {
	mu     sync.Mutex
	runner chronyRunner
	path   string
	Access UPnPAccess
}

// NewWebhookHost wires the registry over a state directory.
func NewWebhookHost(dir string) *WebhookHost {
	return &WebhookHost{
		runner: osChronyRunner{},
		path:   filepath.Join(dir, "webhooks.json"),
	}
}

func (h *WebhookHost) load() ([]secpolicy.Webhook, error) {
	raw, err := h.runner.ReadFile(h.path)
	if os.IsNotExist(err) {
		return []secpolicy.Webhook{}, nil
	}
	if err != nil {
		return nil, err
	}
	var j webhookJournal
	if err := json.Unmarshal(raw, &j); err != nil || j.SchemaVersion != webhookJournalSchema {
		return nil, errors.New("webhooks: journal is corrupt")
	}
	return j.Webhooks, nil
}

func (h *WebhookHost) persist(list []secpolicy.Webhook) error {
	j := webhookJournal{SchemaVersion: webhookJournalSchema, Webhooks: list}
	raw, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(h.path), ".webhooks-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, h.path)
}

// List returns the registry.
func (h *WebhookHost) List() ([]secpolicy.Webhook, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.load()
}

// Add validates and persists one webhook. The secret reference is
// stored verbatim — the secret itself stays in the vault.
func (h *WebhookHost) Add(w secpolicy.Webhook) error {
	if w.ID == "" || w.URL == "" || w.SecretRef == "" {
		return errors.New("secpolicy: webhook id+url+secret required")
	}
	if len(w.ID) > 64 || len(w.URL) > 512 || len(w.SecretRef) > 256 {
		return errors.New("webhooks: field exceeds length bound")
	}
	if !strings.HasPrefix(w.URL, "https://") {
		return errors.New("webhooks: url must be https")
	}
	if w.MaxRetries < 0 || w.MaxRetries > 10 || w.BackoffSec < 0 || w.BackoffSec > 3600 {
		return errors.New("webhooks: retry bounds exceeded")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	list, err := h.load()
	if err != nil {
		return err
	}
	for i := range list {
		if list[i].ID == w.ID {
			list[i] = w
			return h.persist(list)
		}
	}
	list = append(list, w)
	return h.persist(list)
}

// Delete removes one webhook by id.
func (h *WebhookHost) Delete(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	list, err := h.load()
	if err != nil {
		return err
	}
	out := list[:0]
	for _, w := range list {
		if w.ID != id {
			out = append(out, w)
		}
	}
	return h.persist(out)
}

// ServeWebhooks answers:
//
//	GET    /agent/v1/webhooks           — registry (Observe)
//	PUT    /agent/v1/webhooks           — add/update (ConfigureNetwork)
//	DELETE /agent/v1/webhooks/<id>      — remove (ConfigureNetwork)
func (h *WebhookHost) ServeWebhooks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	path := r.URL.EscapedPath()
	switch {
	case path == WebhooksPath && r.Method == http.MethodGet:
		list, err := h.List()
		if err != nil {
			problem(w, 503, "webhooks_journal_unavailable")
			return
		}
		if list == nil {
			list = []secpolicy.Webhook{}
		}
		writeJSONAgent(w, 200, map[string]any{
			"schemaVersion":       webhookJournalSchema,
			"deliveryImplemented": false,
			"webhooks":            list,
		})
	case path == WebhooksPath && r.Method == http.MethodPut:
		if !h.authorizeWebhookConfig(w, r) {
			return
		}
		var w2 secpolicy.Webhook
		raw, err := readBoundedBody(r, 8<<10)
		if err != nil || json.Unmarshal(raw, &w2) != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if err := h.Add(w2); err != nil {
			writeJSONAgent(w, 422, map[string]string{"status": "refused", "reason": err.Error()})
			return
		}
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
	case strings.HasPrefix(path, WebhooksPath+"/") && r.Method == http.MethodDelete:
		if !h.authorizeWebhookConfig(w, r) {
			return
		}
		id := strings.TrimPrefix(path, WebhooksPath+"/")
		if err := h.Delete(id); err != nil {
			problem(w, 503, "webhooks_journal_unavailable")
			return
		}
		writeJSONAgent(w, 200, map[string]string{"status": "ok"})
	default:
		problem(w, 404, "unknown_operation")
	}
}

// authorizeWebhookConfig gates mutations on ConfigureNetwork.
func (h *WebhookHost) authorizeWebhookConfig(w http.ResponseWriter, r *http.Request) bool {
	if h.Access == nil {
		problem(w, 503, "webhooks_unauthorized_surface")
		return false
	}
	v := r.Header.Get("Authorization")
	if len(v) < 7 || v[:7] != "Bearer " {
		problem(w, 401, "unauthorized")
		return false
	}
	if _, err := h.Access.Authorize(v[7:], identity.ConfigureNetwork); err != nil {
		problem(w, 403, "forbidden")
		return false
	}
	return true
}
