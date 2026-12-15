package objectlisters

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/object"
	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

func TestReacceptCatalogObserverPrincipalCannotCrossServiceScopes(t *testing.T) {
	const key = "synthetic-principal-scope-key"
	cat, err := xray.OpenFileCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := CatalogObserver("/xray/v1/objects/", identity.ForwardedAccess{Secret: key}, http.NotFoundHandler(), NewXrayUserLister(cat))
	for _, tc := range []struct {
		name   string
		role   identity.Role
		status int
	}{
		{CatalogObserverPrincipal, identity.ReadOnly, 200},
		{CatalogObserverPrincipal, identity.Owner, 403},
		{"duck-api-delivery", identity.NetworkAdmin, 403},
		{"duck-api-node-auth", identity.ReadOnly, 403},
		{"operator", identity.Owner, 403},
		{"reception", identity.Reception, 403},
	} {
		t.Run(tc.name+string(tc.role), func(t *testing.T) {
			req := httptest.NewRequest("GET", "/xray/v1/objects/xray.user", nil)
			req.Header.Set("Authorization", "Bearer "+identity.ForwardedToken(key, identity.User{Username: tc.name, Role: tc.role}))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("scope crossing: %s %s -> %d", tc.name, tc.role, w.Code)
			}
		})
	}
}
func TestReacceptCatalogSnapshotDigestDoesNotDependOnSecretBytes(t *testing.T) {
	cat, err := xray.OpenFileCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	user := xray.User{ID: "user", ServerID: "server", Name: "alice", UUID: "synthetic-old-secret"}
	if err := cat.UpsertUser(t.Context(), user); err != nil {
		t.Fatal(err)
	}
	before, err := NewXrayUserLister(cat).List(t.Context(), "", object.CollectionParams{})
	if err != nil {
		t.Fatal(err)
	}
	// Compare projections with the same public updatedAt: a digest must not give
	// an observer a password-guessing oracle over hidden catalog fields.
	users, _ := cat.ListUsers(t.Context(), "")
	user = users[0]
	user.UUID = "synthetic-new-secret"
	first := xrayUserToView(users[0])
	if before.SnapshotID != xraySnapshotID("user", []object.ViewObject{first}) {
		t.Fatal("production snapshot hashes hidden catalog fields")
	}
	second := xrayUserToView(user)
	if xraySnapshotID("user", []object.ViewObject{first}) != xraySnapshotID("user", []object.ViewObject{second}) {
		t.Fatal("safe projections depend on secret")
	}
	if strings.Contains(before.SnapshotID, "synthetic") {
		t.Fatal("secret in snapshot ID")
	}
}
func TestReacceptOversizedCatalogNeverClaimsComplete(t *testing.T) {
	l := catalogLister{kind: "xray.user", fetch: func(context.Context, string) ([]object.ViewObject, string, error) {
		return make([]object.ViewObject, object.MaxCollectionItems+1), "snapshot", nil
	}}
	col, err := l.List(t.Context(), "", object.CollectionParams{})
	if err != nil || col.Complete || len(col.Items) != 0 || len(col.Issues) == 0 {
		t.Fatal("oversized catalog silently truncated")
	}
}
