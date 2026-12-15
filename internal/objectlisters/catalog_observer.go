package objectlisters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/CrazyDuckLab/DuckOS/internal/engine"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/object"
)

const CatalogObserverPrincipal = "duck-api-object-reader"

// CatalogObserver exposes safe projections of the Agent's already-open catalog.
// It owns no persistence, accepts only authenticated observation, and delegates
// every other path to the existing service without changing its authorization.
func CatalogObserver(prefix string, access interface {
	Authorize(string, identity.Permission) (identity.User, error)
}, next http.Handler, listers ...engine.ObjectLister) http.Handler {
	byKind := make(map[string]engine.ObjectLister, len(listers))
	for _, l := range listers {
		byKind[l.Kind()] = l
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.EscapedPath(), prefix) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		fail := func(status int) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "catalog observation unavailable"})
		}
		if access == nil {
			fail(http.StatusServiceUnavailable)
			return
		}
		user, err := access.Authorize(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), identity.Observe)
		if err != nil || user.Username != CatalogObserverPrincipal || user.Role != identity.ReadOnly {
			fail(http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			fail(http.StatusMethodNotAllowed)
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			fail(http.StatusBadRequest)
			return
		}
		l := byKind[strings.TrimPrefix(r.URL.EscapedPath(), prefix)]
		if l == nil {
			fail(http.StatusNotFound)
			return
		}
		col, err := l.List(r.Context(), "", object.CollectionParams{Limit: object.MaxCollectionItems})
		if err != nil || !col.Complete {
			fail(http.StatusServiceUnavailable)
			return
		}
		// Do not misrepresent a truncated catalog as a complete source snapshot.
		if col.Total != nil && *col.Total > len(col.Items) {
			fail(http.StatusServiceUnavailable)
			return
		}
		data, err := json.Marshal(col)
		if err != nil || len(data) > 128<<10 {
			fail(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(data)
	})
}

// NewRemoteCatalogLister retains catalog pagination and unavailable semantics
// while fetching the Agent's safe projection afresh on each public read.
func NewRemoteCatalogLister(kind string, fetch func(context.Context) (object.Collection, error)) engine.ObjectLister {
	return catalogLister{kind: kind, fetch: func(ctx context.Context, token string) ([]object.ViewObject, string, error) {
		col, err := fetch(ctx)
		if err != nil {
			return nil, "", err
		}
		if !col.Complete || col.SnapshotID == "" || (col.Total != nil && *col.Total != len(col.Items)) {
			return nil, "", errors.New("incomplete catalog snapshot")
		}
		return col.Items, col.SnapshotID, nil
	}}
}
