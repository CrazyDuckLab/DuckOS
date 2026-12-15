// postapply_test.go: the post-firewall-apply hook (the compose-gap
// witness — after a config Safe Apply the re-rendered input chain no
// longer held the VXLAN underlay accepts and overlay traffic died).
package network

import (
	"testing"
)

func TestSetPostFirewallApply(t *testing.T) {
	a := &ManagedRoutingAdapter{}
	called := false
	if err := a.SetPostFirewallApply(func() { called = true }); err != nil {
		t.Fatalf("SetPostFirewallApply: %v", err)
	}
	if a.postFirewallApply == nil {
		t.Fatal("hook must be stored")
	}
	a.postFirewallApply()
	if !called {
		t.Fatal("the stored hook must be invocable")
	}
}
