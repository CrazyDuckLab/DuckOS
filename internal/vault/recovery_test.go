// vault/recovery_test.go: the disaster-recovery lifecycle — export,
// simulated total loss, fresh install, operator-provided master,
// restore, credential verification — plus every fault injection the
// operator can hit.
package vault

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func recoveryTestKey(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }

func recoveryFixture(t *testing.T) (string, []byte, []byte, Reference, Reference) {
	t.Helper()
	orig := privateDirectory(t)
	key := recoveryTestKey(1)
	store, err := InitializeStore(orig, key)
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	live, err := store.Put(strings.Repeat("a", 32), "wifi-ap", []byte("passphrase-live"))
	if err != nil {
		t.Fatalf("put live: %v", err)
	}
	doomed, err := store.Put(strings.Repeat("b", 32), "xray-credential", []byte("password-doomed"))
	if err != nil {
		t.Fatalf("put doomed: %v", err)
	}
	if err := store.Revoke(strings.Repeat("b", 32), doomed.Revision, strings.Repeat("c", 32), "credential rotated out"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	envelope, err := store.ExportDatabase()
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	return orig, key, envelope, live, doomed
}

func TestRecoveryFullLifecycleOnFreshInstall(t *testing.T) {
	_, key, envelope, live, doomed := recoveryFixture(t)

	// Simulated total device loss: a fresh empty directory.
	fresh := privateDirectory(t)
	if err := RestoreDatabase(fresh, key, envelope); err != nil {
		t.Fatalf("restore: %v", err)
	}
	// The restored store opens with the operator master and the live
	// credential decrypts.
	store, err := OpenStore(fresh, key)
	if err != nil {
		t.Fatalf("open restored: %v", err)
	}
	defer store.Close()
	secret, err := store.Get(live)
	if err != nil {
		t.Fatalf("live credential must decrypt: %v", err)
	}
	if string(secret.Reveal()) != "passphrase-live" {
		t.Fatalf("restored plaintext mismatch: %q", secret.Reveal())
	}
	secret.Clear()
	// The tombstone restored verbatim: the revoked credential stays
	// revoked — no resurrection.
	raw, err := json.Marshal(store.db.Tombstones)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), doomed.Revision) {
		t.Fatal("the revocation tombstone must restore verbatim")
	}
}

func TestRecoveryWrongMasterRefused(t *testing.T) {
	_, _, envelope, _, _ := recoveryFixture(t)
	fresh := privateDirectory(t)
	// The MAC derives from the master, so a wrong master fails the
	// MAC check first; the key-id comparison below it would catch a
	// re-MACed envelope. Either typed refusal is fail-closed.
	err := RestoreDatabase(fresh, recoveryTestKey(2), envelope)
	if err == nil {
		t.Fatal("a different master must be refused")
	}
	if err != ErrKeyMismatch && !strings.Contains(err.Error(), "MAC mismatch") {
		t.Fatalf("typed refusal expected, got %v", err)
	}
	// The refused restore must not have seeded anything.
	if entries, _ := os.ReadDir(fresh); len(entries) != 0 {
		t.Fatalf("a refused restore must leave the target untouched, got %v", entries)
	}
}

func TestRecoveryCorruptEnvelopeRefused(t *testing.T) {
	_, key, envelope, _, _ := recoveryFixture(t)
	fresh := privateDirectory(t)
	// Flip one byte of the MAC.
	var env map[string]any
	if err := json.Unmarshal(envelope, &env); err != nil {
		t.Fatal(err)
	}
	mac := env["mac"].(string)
	flipped := append([]byte(nil), mac...)
	flipped[0] ^= 0x01
	env["mac"] = hex.EncodeToString(flipped)
	corrupt, _ := json.Marshal(env)
	if err := RestoreDatabase(fresh, key, corrupt); err == nil || !strings.Contains(err.Error(), "MAC mismatch") {
		t.Fatalf("corrupt MAC must be refused, got %v", err)
	}
	// Truncated envelope.
	if err := RestoreDatabase(fresh, key, envelope[:len(envelope)/2]); err == nil {
		t.Fatal("truncated envelope must be refused")
	}
}

func TestRecoveryOntoExistingVaultRefused(t *testing.T) {
	_, key, envelope, _, _ := recoveryFixture(t)
	// A directory that already holds an authoritative vault.
	existing := privateDirectory(t)
	store, err := InitializeStore(existing, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(strings.Repeat("d", 32), "wifi-ap", []byte("already-authoritative")); err != nil {
		t.Fatal(err)
	}
	store.Close()
	if err := RestoreDatabase(existing, key, envelope); err != ErrExistingDatabase {
		t.Fatalf("existing vault must be refused with ErrExistingDatabase, got %v", err)
	}
}

func TestRecoveryAllTombstonedSnapshotFailsProbe(t *testing.T) { //nolint:dupl
	orig := privateDirectory(t)
	key := recoveryTestKey(3)
	store, err := InitializeStore(orig, key)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(strings.Repeat("e", 32), "wifi-ap", []byte("secret-value"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Revoke(strings.Repeat("e", 32), ref.Revision, strings.Repeat("c", 32), "wipe before decommission"); err != nil {
		t.Fatal(err)
	}
	envelope, err := store.ExportDatabase()
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	fresh := privateDirectory(t)
	if err := RestoreDatabase(fresh, key, envelope); err == nil || err != ErrEmptyProbe {
		t.Fatalf("an all-tombstoned snapshot must fail the recovery probe, got %v", err)
	}
}

func TestRecoveryTamperedPayloadRefused(t *testing.T) {
	_, key, envelope, _, _ := recoveryFixture(t)
	// Tamper with the payload without touching the MAC.
	var env map[string]any
	if err := json.Unmarshal(envelope, &env); err != nil {
		t.Fatal(err)
	}
	env["payload"] = json.RawMessage(`{"version":1,"keyId":"x","records":[]}`)
	tampered, _ := json.Marshal(env)
	fresh := privateDirectory(t)
	if err := RestoreDatabase(fresh, key, tampered); err == nil {
		t.Fatal("a tampered payload must fail the MAC check")
	}
}

func TestRecoveryMACBindingToMaster(t *testing.T) {
	// The MAC key is derived from the master: an envelope from key A
	// re-MACed by an attacker without A's master cannot open under B.
	keyA, keyB := recoveryTestKey(4), recoveryTestKey(5)
	dir := privateDirectory(t)
	store, err := InitializeStore(dir, keyA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put("deadbeefdeadbeefdeadbeefdeadbeef", "wifi-ap", []byte("v")); err != nil {
		t.Fatal(err)
	}
	envelope, err := store.ExportDatabase()
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	var env map[string]any
	if err := json.Unmarshal(envelope, &env); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(env["payload"])
	// Attacker re-computes the MAC under keyB (no knowledge of keyA).
	mac := hmac.New(sha256.New, recoveryMAC(keyB))
	_, _ = mac.Write(payload)
	env["mac"] = hex.EncodeToString(mac.Sum(nil))
	reforged, _ := json.Marshal(env)
	fresh := privateDirectory(t)
	// The key-id check fires first: the payload names keyA.
	if err := RestoreDatabase(fresh, keyB, reforged); err == nil {
		t.Fatal("a reforged envelope must be refused")
	}
}
