// protocol_vni_test.go: the launcher-side VNI admission bounds. The
// validation is pure (no kernel touch), so the boundary runs on every
// host (CA-005).
package brportlaunch

import "testing"

func TestValidateVxlanAddVNIBounds(t *testing.T) {
	base := Request{Op: OpVxlanAdd, VxlanName: "vxlan-a", Local: "10.0.0.1", Dev: "wan0"}
	for _, vni := range []int{1, 100, MaxVNI} {
		r := base
		r.VNI = vni
		if err := validateVxlanAdd(r); err != nil {
			t.Fatalf("VNI %d must be admitted: %v", vni, err)
		}
	}
	for _, vni := range []int{0, -1, MaxVNI + 1, 1 << 24} {
		r := base
		r.VNI = vni
		if err := validateVxlanAdd(r); err == nil {
			t.Fatalf("VNI %d must be refused before any effect", vni)
		}
	}
}
