package vxlan

import "testing"

// Recorded ip -d -j link output shape from the prior isolated Linux witness.
// The production launcher returns JSON, not the legacy human-readable format.
func TestReacceptVerifyAcceptsProductionJSONReadback(t *testing.T) {
	want := VxlanLink{Name: "vxlan-b", VNI: 16777215, Local: "192.0.2.1", Dev: "auditunder", MTU: 1450, DstPort: 4789}
	raw := `[{"ifname":"vxlan-b","mtu":1450,"linkinfo":{"info_kind":"vxlan","info_data":{"id":16777215,"local":"192.0.2.1","link":"auditunder","port":4789,"learning":true}}}]`
	if err := compareVxlanReadback(want, raw); err != nil {
		t.Fatalf("correct production JSON rejected: %v", err)
	}
}
