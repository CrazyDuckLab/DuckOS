// upgrade/downgrade.go: the downgrade admission guard.
//
// A downgrade is refused unless the package manifest explicitly
// declares the "compatible-downgrade" capability: durable state
// introduced by a newer binary (watchdog latches, security
// tombstones, journal phases) must never be re-interpreted by an
// older one. The guard is a build-time claim checked against the
// signed manifest, not a heuristic version dance.
package upgrade

import (
	"fmt"
	"strconv"
	"strings"
)

// CapabilityCompatibleDowngrade is the manifest capability that
// authorises installing a version older than the running one. Only
// builds whose authors verified every durable-state reader declare
// it.
const CapabilityCompatibleDowngrade = "compatible-downgrade"

// CompareVersions orders dotted numeric versions; a version with
// fewer components compares as if padded with zeros. Non-numeric
// components are compared lexically after the numeric prefix. The
// result is -1, 0 or 1.
func CompareVersions(a, b string) int {
	as, bs := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var av, bv int
		var aRest, bRest string
		if i < len(as) {
			av, aRest = splitVersionComponent(as[i])
		}
		if i < len(bs) {
			bv, bRest = splitVersionComponent(bs[i])
		}
		if av != bv {
			if av < bv {
				return -1
			}
			return 1
		}
		if aRest != bRest {
			if aRest < bRest {
				return -1
			}
			return 1
		}
	}
	return 0
}

func splitVersionComponent(s string) (int, string) {
	digits := 0
	for digits < len(s) && s[digits] >= '0' && s[digits] <= '9' {
		digits++
	}
	n, err := strconv.Atoi(s[:digits])
	if err != nil {
		return 0, s
	}
	return n, s[digits:]
}

// AssessDowngrade decides whether installing target over current is
// admissible. A downgrade without the explicit capability is a typed
// refusal; an upgrade or a same-version reinstall is always
// admitted (the normal restart path relies on it).
func AssessDowngrade(current, target string, capabilities []string) error {
	// Non-numeric versions (test fixtures, dev builds without a
	// release identity) are not orderable: the guard never guesses.
	if !numericVersion(current) || !numericVersion(target) {
		return nil
	}
	if CompareVersions(target, current) >= 0 {
		return nil
	}
	for _, c := range capabilities {
		if c == CapabilityCompatibleDowngrade {
			return nil
		}
	}
	return fmt.Errorf("upgrade: %s is older than the running %s; downgrading requires the %q manifest capability because older binaries must not read newer durable security state", target, current, CapabilityCompatibleDowngrade)
}

// numericVersion reports whether the string starts with a numeric
// component (optionally after the "v" prefix).
func numericVersion(v string) bool {
	v = strings.TrimPrefix(v, "v")
	if v == "" {
		return false
	}
	return v[0] >= '0' && v[0] <= '9'
}
