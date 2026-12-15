package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/CrazyDuckLab/DuckOS/internal/engine"
	"github.com/CrazyDuckLab/DuckOS/internal/identity"
	"github.com/CrazyDuckLab/DuckOS/internal/object"
	"github.com/CrazyDuckLab/DuckOS/internal/objectlisters"
)

type agentCatalogLister struct {
	kind, key string
	source    *agentLinuxSource
}

func registerAgentCatalogListers(e *engine.Engine, s *agentLinuxSource, key string) {
	for _, kind := range []string{"wireguard.server", "wireguard.peer", "xray.server", "xray.user", "xray.profile", "xray.subscription"} {
		l := agentCatalogLister{kind: kind, key: key, source: s}
		e.RegisterObjectLister(objectlisters.NewRemoteCatalogLister(kind, l.fetch))
	}
}
func (l agentCatalogLister) fetch(ctx context.Context) (object.Collection, error) {
	var col object.Collection
	if l.source == nil || l.source.client == nil || l.key == "" {
		return col, errors.New("catalog source unavailable")
	}
	domain, _, ok := strings.Cut(l.kind, ".")
	if !ok || (domain != "xray" && domain != "wireguard") {
		return col, errors.New("invalid catalog kind")
	}
	path := "/agent/v1/" + domain + "/" + domain + "/v1/objects/" + l.kind
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+path, nil)
	if err != nil {
		return col, err
	}
	req.Header.Set("Authorization", "Bearer "+identity.ForwardedToken(l.key, identity.User{Username: objectlisters.CatalogObserverPrincipal, Role: identity.ReadOnly}))
	resp, err := l.source.client.Do(req)
	if err != nil {
		return col, errors.New("Agent unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return col, errors.New("Agent catalog unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (128<<10)+1))
	if err != nil || len(data) > 128<<10 {
		return col, errors.New("invalid Agent catalog response")
	}
	if err := json.Unmarshal(data, &col); err != nil || !col.Complete || len(col.Items) > object.MaxCollectionItems {
		return col, errors.New("incomplete Agent catalog response")
	}
	for _, row := range col.Items {
		if row.Ref.Kind != l.kind {
			return col, errors.New("mismatched catalog kind")
		}
	}
	return col, nil
}
