package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

type tunnelReadEngine struct{ *testEngine }

func (*tunnelReadEngine) ExternalTunnels(context.Context) ([]byte, error) {
	return []byte(`{"schemaVersion":1,"supported":true,"daemons":[],"kernelLinks":[],"managedByDuckOS":false}`), nil
}

func TestReadRoutesDoNotFallThroughToOverview(t *testing.T) {
	e := &tunnelReadEngine{&testEngine{}}
	h := handler(t, e)
	for _, path := range []string{"external-tunnels", "linkfacts", "linktools", "conntrack", "explain", "nat66", "time", "acceptance"} {
		t.Run(path, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/v1/"+path, nil)
			r.Header.Set("Authorization", "Bearer "+testToken)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if e.calls != 0 {
				e.calls = 0
				t.Fatal("wrong response: read dispatched to Overview")
			}
			if path == "external-tunnels" {
				want, _ := e.ExternalTunnels(r.Context())
				if w.Code != 200 || w.Body.String() != string(want) {
					t.Fatalf("unexpected tunnel payload: %d %s", w.Code, w.Body.String())
				}
			} else if w.Code != 503 {
				t.Fatalf("unwired observer must report unavailable, got %d", w.Code)
			}
		})
	}
}
