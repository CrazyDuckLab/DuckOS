// backup/inventory.go: the authoritative state-domain inventory for
// backup export. A domain is a root directory plus a kind; the
// collector walks each existing root under hard bounds and produces
// manifest entries plus in-memory sources for the builder.
//
// Secret-material policy is explicit and fail-closed:
//
//   - Vault records (/var/lib/duckos-agent/vault/records) are
//     ciphertext at rest and ARE exported — a restore cannot
//     re-materialise credentials without them.
//   - The vault master key is NEVER exported by the default
//     inventory: restoring it onto another host without the
//     operator's explicit recovery workflow would silently grant
//     every recorded secret. It is reported as an exclusion.
//   - Rendered plaintext credentials (hostapd.conf, PPP chap/pap
//     secrets) are NEVER exported; they are re-materialised from
//     the vault at apply time. They are reported as exclusions.
//
// Transient runtime state (DHCP leases, launcher sockets, staging
// directories) is not authoritative state and is not collected.
package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Exclusion records one secret-material path deliberately left out
// of the export, so an operator can see exactly what a backup does
// not carry.
type Exclusion struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Domain is one authoritative state root.
type Domain struct {
	// Name is the bounded domain identifier surfaced in the UI.
	Name string `json:"name"`
	// Root is the absolute filesystem root of the domain. A
	// missing root skips the domain (Optional) or fails the
	// export (fail-closed for domains marked Required).
	Root     string `json:"root"`
	Kind     Kind   `json:"kind"`
	Required bool   `json:"required,omitempty"`
	// Prefix inside the archive; entries are archived as
	// <Prefix>/<relative path under Root>.
	Prefix string `json:"prefix"`
	// APIOwned marks a domain whose root lives under the API's
	// private state (/var/lib/duckos/*, written by the duckos
	// service user). The zero-capability agent cannot read it by
	// design: a permission failure on an APIOwned domain is an
	// honest exclusion note, never a silent loss — the backup
	// status reports exactly which API-side domains the agent's
	// export does not cover.
	APIOwned bool `json:"apiOwned,omitempty"`
}

// DefaultInventory is the canonical export inventory. The list is
// closed: an unlisted path is not authoritative state.
func DefaultInventory() []Domain {
	return []Domain{
		{Name: "network-config", Root: "/var/lib/duckos/config", Kind: KindNetwork, Required: true, APIOwned: true, Prefix: "network/canonical"},
		{Name: "network-journal", Root: "/var/lib/duckos-agent/network", Kind: KindNetwork, Required: true, Prefix: "network/agent"},
		{Name: "firewall-journal", Root: "/var/lib/duckos-agent/fw-state", Kind: KindState, Prefix: "firewall"},
		{Name: "wan-providers", Root: "/var/lib/duckos-agent/wan-providers.json", Kind: KindConfig, Prefix: "wan"},
		{Name: "multiwan-topology", Root: "/var/lib/duckos-agent/multiwan-topology.json", Kind: KindConfig, Prefix: "multiwan"},
		{Name: "wifi-plan", Root: "/var/lib/duckos-agent/wifi-topology.json", Kind: KindConfig, Prefix: "wifi"},
		{Name: "wifi-journal", Root: "/var/lib/duckos-agent/wifi-state", Kind: KindState, Prefix: "wifi/journal"},
		{Name: "cellular-plan", Root: "/var/lib/duckos-agent/cellular-plan.json", Kind: KindConfig, Prefix: "cellular"},
		{Name: "cellular-journal", Root: "/var/lib/duckos-agent/cellular-state", Kind: KindState, Prefix: "cellular/journal"},
		{Name: "portal-state", Root: "/var/lib/duckos-agent/portal", Kind: KindState, Prefix: "portal"},
		{Name: "hotel-state", Root: "/var/lib/duckos-agent/hotel", Kind: KindState, Prefix: "hotel"},
		{Name: "xray-catalog", Root: "/var/lib/duckos-agent/xray", Kind: KindState, Prefix: "xray"},
		{Name: "wireguard-catalog", Root: "/var/lib/duckos-agent/wireguard", Kind: KindState, Prefix: "wireguard"},
		{Name: "qos-state", Root: "/var/lib/duckos-agent/qos", Kind: KindState, Prefix: "qos"},
		{Name: "ztp-state", Root: "/var/lib/duckos-agent/ztp", Kind: KindState, Prefix: "ztp"},
		{Name: "frr-state", Root: "/var/lib/duckos-agent/frr", Kind: KindState, Prefix: "frr"},
		{Name: "upnp-trust", Root: "/var/lib/duckos-agent/upnp-trust.json", Kind: KindState, Prefix: "upnp"},
		{Name: "vault-records", Root: "/var/lib/duckos-agent/vault/records", Kind: KindVault, Required: true, Prefix: "vault/records"},
		{Name: "identity", Root: "/var/lib/duckos/identity", Kind: KindIdentity, Required: true, APIOwned: true, Prefix: "identity"},
		{Name: "policy", Root: "/var/lib/duckos/policy", Kind: KindIdentity, APIOwned: true, Prefix: "policy"},
		{Name: "audit", Root: "/var/lib/duckos/state/audit", Kind: KindAudit, APIOwned: true, Prefix: "audit"},
		{Name: "watchdog-state", Root: "/var/lib/duckos-agent/watchdog-state.json", Kind: KindState, Prefix: "watchdog"},
		{Name: "backup-journal", Root: "/var/lib/duckos-agent/backup-journal", Kind: KindState, Prefix: "backup/journal"},
	}
}

// SecretExclusions lists the plaintext secret material the default
// export refuses to carry, whether or not the file exists.
func SecretExclusions() []Exclusion {
	return []Exclusion{
		{Path: "/var/lib/duckos-agent/vault/master.key", Reason: "vault master key never travels in a backup; use the operator recovery workflow"},
		{Path: "/var/lib/duckos/vault/master", Reason: "vault master recovery root never travels in a backup"},
		{Path: "/etc/duckos/hostapd.conf", Reason: "rendered Wi-Fi passphrases are re-materialised from the vault at apply time"},
		{Path: "/var/lib/duckos-agent/wan-ppp", Reason: "rendered PPP chap/pap secrets are re-materialised from the vault at apply time"},
		{Path: "/var/lib/duckos-dnsmasq/leases", Reason: "transient DHCP lease state is not authoritative"},
	}
}

// InventoryOptions bound the walk.
type InventoryOptions struct {
	// MaxFileBytes caps one collected file; larger files are
	// skipped with an exclusion note (state files are small).
	MaxFileBytes int64
	// MaxEntries caps the whole inventory.
	MaxEntries int
}

// InventoryResult is everything the builder needs plus the honesty
// record of what was skipped.
type InventoryResult struct {
	Entries    []Entry
	Sources    map[string]Source
	Exclusions []Exclusion
	Domains    []string
}

// CollectInventory walks the supplied domains and returns the
// manifest entries plus streaming sources. Every read failure is
// fail-closed: the export aborts rather than producing a backup
// that silently misses authoritative state.
func CollectInventory(domains []Domain, opts InventoryOptions) (*InventoryResult, error) {
	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = 16 << 20
	}
	if opts.MaxEntries <= 0 {
		opts.MaxEntries = MaxEntries
	}
	res := &InventoryResult{Sources: map[string]Source{}}
	for _, d := range domains {
		if d.Root == "" || d.Prefix == "" {
			return nil, fmt.Errorf("backup: domain %s has an empty root or prefix", d.Name)
		}
		if strings.Contains(d.Root, "..") {
			return nil, fmt.Errorf("backup: domain %s root is not canonical", d.Name)
		}
		st, err := os.Lstat(d.Root)
		if err != nil {
			if os.IsNotExist(err) && !d.Required {
				res.Exclusions = append(res.Exclusions, Exclusion{Path: d.Root, Reason: "domain " + d.Name + " is not present on this host"})
				continue
			}
			if os.IsPermission(err) && d.APIOwned {
				res.Exclusions = append(res.Exclusions, Exclusion{Path: d.Root, Reason: "domain " + d.Name + " is API-owned private state; the zero-capability agent cannot read it, so the agent's export does not cover it"})
				continue
			}
			return nil, fmt.Errorf("backup: domain %s root %s: %w", d.Name, d.Root, err)
		}
		res.Domains = append(res.Domains, d.Name)
		if st.Mode().IsRegular() {
			if err := collectFile(res, d, d.Root, "", opts); err != nil {
				return nil, err
			}
			continue
		}
		if !st.IsDir() {
			return nil, fmt.Errorf("backup: domain %s root is neither file nor directory", d.Name)
		}
		// Walk with deterministic order; skip symlinks and
		// non-regular members fail-closed.
		relPaths := []string{}
		walkErr := filepath.WalkDir(d.Root, func(path string, de fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if path == d.Root {
				return nil
			}
			relPaths = append(relPaths, strings.TrimPrefix(strings.TrimPrefix(path, d.Root), "/"))
			return nil
		})
		if walkErr != nil {
			if os.IsPermission(walkErr) && d.APIOwned {
				res.Exclusions = append(res.Exclusions, Exclusion{Path: d.Root, Reason: "domain " + d.Name + " is API-owned private state; the zero-capability agent cannot read it, so the agent's export does not cover it"})
				continue
			}
			return nil, fmt.Errorf("backup: domain %s walk: %w", d.Name, walkErr)
		}
		sort.Strings(relPaths)
		for _, rel := range relPaths {
			if err := collectFile(res, d, filepath.Join(d.Root, rel), rel, opts); err != nil {
				return nil, err
			}
			if len(res.Entries) > opts.MaxEntries {
				return nil, fmt.Errorf("backup: inventory exceeds %d entries", opts.MaxEntries)
			}
		}
	}
	return res, nil
}

func collectFile(res *InventoryResult, d Domain, abs, rel string, opts InventoryOptions) error {
	st, err := os.Lstat(abs)
	if err != nil {
		return fmt.Errorf("backup: domain %s: %w", d.Name, err)
	}
	if !st.Mode().IsRegular() {
		res.Exclusions = append(res.Exclusions, Exclusion{Path: abs, Reason: "not a regular file (symlink/device/socket are never exported)"})
		return nil
	}
	if st.Size() > opts.MaxFileBytes {
		res.Exclusions = append(res.Exclusions, Exclusion{Path: abs, Reason: fmt.Sprintf("file exceeds the %d byte collection cap", opts.MaxFileBytes)})
		return nil
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return fmt.Errorf("backup: domain %s file %s: %w", d.Name, abs, err)
	}
	archivePath := d.Prefix
	if rel != "" {
		archivePath = d.Prefix + "/" + rel
	} else {
		archivePath = d.Prefix + "/" + filepath.Base(abs)
	}
	entry := Entry{
		Path:  archivePath,
		Kind:  d.Kind,
		Size:  int64(len(data)),
		Mode:  0o600,
		MTime: st.ModTime().Unix(),
		Owner: "duckos-agent",
	}
	sum := sha256Sum(data)
	entry.Digest = sum
	res.Entries = append(res.Entries, entry)
	path := archivePath
	res.Sources[path] = Source{Entry: entry, Data: func() (io.Reader, error) {
		return newSliceReader(data), nil
	}}
	return nil
}

func sha256Sum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type sliceReader struct {
	b []byte
	i int
}

func newSliceReader(b []byte) io.Reader { return &sliceReader{b: b} }

func (s *sliceReader) Read(p []byte) (int, error) {
	if s.i >= len(s.b) {
		return 0, io.EOF
	}
	n := copy(p, s.b[s.i:])
	s.i += n
	return n, nil
}
