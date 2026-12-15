// speedlab/config.go: the runtime policy configuration. Pure data,
// shared by the Linux host (speedlab_linux.go) and the unsupported
// stub (host_other.go).
package speedlab

import "time"

// RuntimeConfig is the platform-specific policy. The
// production wiring reads this from /etc/duckos/speedlab.yaml;
// tests use a stub. An empty AllowedHosts refuses every
// probe — the safe default.
type RuntimeConfig struct {
	AllowedHosts  []string
	AllowPrivate  bool
	AllowLoopback bool
	DialTimeout   time.Duration
	TotalTimeout  time.Duration
	UserAgent     string
}
