package vault

import (
	"strings"
	"testing"
)

func TestWifiPurposeCannotOpenAnotherSecretClass(t *testing.T) {
	key, ref := fixture(t)
	ref.Purpose = "wifi-ap"
	sealed, err := Seal(key, ref, []byte("synthetic-passphrase"))
	if err != nil {
		t.Fatal(err)
	}
	other := ref
	other.Purpose = "tls-private"
	if _, err := Open(key, other, sealed); err == nil {
		t.Fatal("cross-purpose secret opened")
	}
	if !(Reference{ID: strings.Repeat("a", 32), Revision: strings.Repeat("b", 32), KeyID: strings.Repeat("c", 32), Purpose: "wifi-ap"}).valid() {
		t.Fatal("wifi reference rejected")
	}
}
