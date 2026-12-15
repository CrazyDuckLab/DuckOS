package api

import (
	"os"
	"strings"
	"testing"
)

// TestTimeRouteGateAllowlist: the /api/v1/time read was refused at the
// serveAPI gate with "Unknown API operation." because the allowlist
// carried /api/v1/time/config but not /api/v1/time (two-VM witness on
// duck-lab-a: the Time page and the engine.Time proxy 404'd on every
// installed host). The gate and the surface must both admit the GET.
func TestTimeRouteGateAllowlist(t *testing.T) {
	surface := APISurface()
	for _, r := range surface {
		if r.Path == "/api/v1/time" {
			for _, m := range r.Methods {
				if m == "GET" {
					return
				}
			}
			t.Fatalf("/api/v1/time surface lost the GET method: %v", r.Methods)
		}
	}
	t.Fatal("/api/v1/time missing from the API surface manifest")
}

// TestTimeGateSourcePin: the surface manifest and the serveAPI gate
// are separate hand-written lists — the manifest alone does not pin
// the gate. Read the gate expression and require the bare /api/v1/time
// exclusion (the fix for the "Unknown API operation." 404).
func TestTimeGateSourcePin(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), `r.URL.Path != "/api/v1/time"`) {
		t.Fatal("the serveAPI gate no longer admits /api/v1/time — the Time read will 404 on every installed host")
	}
}
