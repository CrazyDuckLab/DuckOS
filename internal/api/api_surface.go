// api/api_surface.go: the machine-readable API surface manifest. The
// routes are the admission contract of this server; the manifest is
// a single typed list so the dashboard and the CLI can render the
// exposed surface without scraping code. The test pins a
// representative subset so a route cannot silently disappear.
package api

// APIRoute is one exposed operation.
type APIRoute struct {
	// Path is the exact request path (prefix-free unless noted).
	Path string `json:"path"`
	// Methods lists the admitted verbs.
	Methods []string `json:"methods"`
	// Surface groups the route for the dashboard.
	Surface string `json:"surface"`
	// Auth states the boundary: "operator" needs a bearer;
	// "node" is the xray node credential; "public" is unauthenticated.
	Auth string `json:"auth"`
	// Mutating marks write operations.
	Mutating bool `json:"mutating,omitempty"`
}

// apiSurface is the canonical manifest. Order: surface, then path.
var apiSurface = []APIRoute{
	{Path: "/api/v1/health", Methods: []string{"GET", "HEAD"}, Surface: "system", Auth: "public"},
	{Path: "/api/v1/ready", Methods: []string{"GET"}, Surface: "system", Auth: "operator"},
	{Path: "/api/v1/readiness", Methods: []string{"GET"}, Surface: "system", Auth: "operator"},
	{Path: "/api/v1/overview", Methods: []string{"GET"}, Surface: "system", Auth: "operator"},
	{Path: "/api/v1/topology", Methods: []string{"GET"}, Surface: "system", Auth: "operator"},
	{Path: "/api/v1/doctor", Methods: []string{"GET"}, Surface: "diagnostics", Auth: "operator"},
	{Path: "/api/v1/capabilities", Methods: []string{"GET"}, Surface: "system", Auth: "operator"},
	{Path: "/api/v1/history", Methods: []string{"GET"}, Surface: "monitoring", Auth: "operator"},
	{Path: "/api/v1/multiwan", Methods: []string{"GET", "PUT"}, Surface: "wan", Auth: "operator", Mutating: true},
	{Path: "/api/v1/modems", Methods: []string{"GET"}, Surface: "wan", Auth: "operator"},
	{Path: "/api/v1/watchdog", Methods: []string{"GET"}, Surface: "system", Auth: "operator"},
	{Path: "/api/v1/watchdog/safe-mode/exit", Methods: []string{"POST"}, Surface: "system", Auth: "operator", Mutating: true},
	{Path: "/api/v1/sdwan", Methods: []string{"GET"}, Surface: "wan", Auth: "operator"},
	{Path: "/api/v1/linkfacts", Methods: []string{"GET"}, Surface: "interfaces", Auth: "operator"},
	{Path: "/api/v1/conntrack", Methods: []string{"GET"}, Surface: "firewall", Auth: "operator"},
	{Path: "/api/v1/explain", Methods: []string{"GET"}, Surface: "diagnostics", Auth: "operator"},
	{Path: "/api/v1/time", Methods: []string{"GET"}, Surface: "system", Auth: "operator"},
	{Path: "/api/v1/time/config", Methods: []string{"PUT"}, Surface: "system", Auth: "operator", Mutating: true},
	{Path: "/api/v1/qos", Methods: []string{"GET"}, Surface: "qos", Auth: "operator"},
	{Path: "/api/v1/qos/apply", Methods: []string{"POST"}, Surface: "qos", Auth: "operator", Mutating: true},
	{Path: "/api/v1/qos/rollback", Methods: []string{"POST"}, Surface: "qos", Auth: "operator", Mutating: true},
	{Path: "/api/v1/ups", Methods: []string{"GET"}, Surface: "system", Auth: "operator"},
	{Path: "/api/v1/ups/probe", Methods: []string{"POST"}, Surface: "system", Auth: "operator", Mutating: true},
	{Path: "/api/v1/sites", Methods: []string{"GET"}, Surface: "services", Auth: "operator"},
	{Path: "/api/v1/wifi (prefix)", Methods: []string{"GET", "POST"}, Surface: "lan", Auth: "operator", Mutating: true},
	{Path: "/api/v1/cellular (prefix)", Methods: []string{"GET", "PUT", "POST"}, Surface: "wan", Auth: "operator", Mutating: true},
	{Path: "/api/v1/hotel (prefix)", Methods: []string{"GET", "PUT", "POST"}, Surface: "services", Auth: "operator", Mutating: true},
	{Path: "/api/v1/portal (prefix)", Methods: []string{"GET", "POST"}, Surface: "services", Auth: "operator", Mutating: true},
	{Path: "/api/v1/dhcp (prefix)", Methods: []string{"GET"}, Surface: "lan", Auth: "operator"},
	{Path: "/api/v1/firewall (prefix)", Methods: []string{"GET"}, Surface: "firewall", Auth: "operator"},
	{Path: "/api/v1/wan (prefix)", Methods: []string{"GET"}, Surface: "wan", Auth: "operator"},
	{Path: "/api/v1/upgrade", Methods: []string{"GET"}, Surface: "system", Auth: "operator"},
	{Path: "/api/v1/upgrade/stage", Methods: []string{"POST"}, Surface: "system", Auth: "operator", Mutating: true},
	{Path: "/api/v1/upgrade/activate", Methods: []string{"POST"}, Surface: "system", Auth: "operator", Mutating: true},
	{Path: "/api/v1/upgrade/rollback", Methods: []string{"POST"}, Surface: "system", Auth: "operator", Mutating: true},
	{Path: "/api/v1/backup", Methods: []string{"GET", "PUT"}, Surface: "backup", Auth: "operator", Mutating: true},
	{Path: "/api/v1/backup/import", Methods: []string{"POST"}, Surface: "backup", Auth: "operator", Mutating: true},
	{Path: "/api/v1/backup/recover", Methods: []string{"POST"}, Surface: "backup", Auth: "operator", Mutating: true},
	{Path: "/api/v1/backup/download", Methods: []string{"GET"}, Surface: "backup", Auth: "operator"},
	{Path: "/api/v1/backup/restore", Methods: []string{"POST"}, Surface: "backup", Auth: "operator", Mutating: true},
	{Path: "/api/v1/frr", Methods: []string{"GET"}, Surface: "routing", Auth: "operator"},
	{Path: "/api/v1/frr/apply", Methods: []string{"POST"}, Surface: "routing", Auth: "operator", Mutating: true},
	{Path: "/api/v1/frr/rollback", Methods: []string{"POST"}, Surface: "routing", Auth: "operator", Mutating: true},
	{Path: "/api/v1/ztp/issue", Methods: []string{"POST"}, Surface: "system", Auth: "operator", Mutating: true},
	{Path: "/api/v1/ztp/redeem", Methods: []string{"POST"}, Surface: "system", Auth: "node", Mutating: true},
	{Path: "/api/v1/wireguard (prefix)", Methods: []string{"GET", "POST", "PUT", "DELETE"}, Surface: "tunnels", Auth: "operator", Mutating: true},
	{Path: "/api/v1/xray (prefix)", Methods: []string{"GET", "POST", "PUT", "DELETE"}, Surface: "tunnels", Auth: "operator", Mutating: true},
	{Path: "/api/v1/vault (prefix)", Methods: []string{"GET", "PUT"}, Surface: "security", Auth: "operator", Mutating: true},
	{Path: "/api/v1/speedlab (prefix)", Methods: []string{"GET", "POST"}, Surface: "diagnostics", Auth: "operator", Mutating: true},
	{Path: "/api/v1/upnp (prefix)", Methods: []string{"GET"}, Surface: "firewall", Auth: "operator"},
	{Path: "/api/v1/wake (prefix)", Methods: []string{"POST"}, Surface: "lan", Auth: "operator", Mutating: true},
	{Path: "/api/v1/objects (prefix)", Methods: []string{"GET", "PUT", "DELETE"}, Surface: "objects", Auth: "operator", Mutating: true},
	{Path: "/api/v1/config (prefix)", Methods: []string{"GET", "POST"}, Surface: "objects", Auth: "operator", Mutating: true},
	{Path: "/api/v1/ddns (prefix)", Methods: []string{"GET", "PUT", "POST", "DELETE"}, Surface: "wan", Auth: "operator", Mutating: true},
}

// APISurface returns the manifest.
func APISurface() []APIRoute {
	out := make([]APIRoute, len(apiSurface))
	copy(out, apiSurface)
	return out
}
