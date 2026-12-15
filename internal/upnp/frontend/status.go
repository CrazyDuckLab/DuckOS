// frontend/status.go: the listener-layer snapshot DTO. Platform-
// neutral so the Agent's UPnP state document compiles on every
// supported development host; the listener implementation that
// produces it (listeners_linux.go) is Linux-only.
package frontend

// FrontendsStatus is the listener-layer snapshot merged into
// the public state document.
type FrontendsStatus struct {
	Running  bool     `json:"running"`
	Ifaces   []string `json:"ifaces,omitempty"`
	Networks []string `json:"networks,omitempty"`
}
