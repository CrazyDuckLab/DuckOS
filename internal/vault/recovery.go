// vault/recovery.go: owner-controlled disaster recovery for the
// vault database.
//
// The master key never travels in a backup. The owner keeps two
// materials out of band:
//
//   - the master key file itself (the same 0600 file the agent reads
//     at startup), and
//   - the vault database snapshot (records + tombstones) exported
//     here as a key-id bound, MAC-sealed envelope that is still
//     ciphertext: every record stays sealed under the master the
//     archive names.
//
// Recovery onto a fresh installation: the operator places the master
// key file, then RestoreDatabase verifies the envelope MAC, refuses a
// key-id mismatch (a snapshot from a different installation cannot be
// planted), refuses an existing authoritative database, seeds the
// journal with the restored ciphertext and finally proves recovery by
// decrypting at least one live (non-tombstoned) record. Tombstones
// restore verbatim, so revoked credentials stay revoked — the
// no-resurrection guard is structural.
package vault

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/CrazyDuckLab/DuckOS/internal/state"
)

// recoveryEnvelope is the sealed database export.
type recoveryEnvelope struct {
	Version int             `json:"version"`
	KeyID   string          `json:"keyId"`
	Payload json.RawMessage `json:"payload"`
	MAC     string          `json:"mac"`
}

// RecoveryVersion pins the envelope format.
const RecoveryVersion = 1

// ErrKeyMismatch marks a recovery envelope sealed under a different
// master key: restoring it would produce unrecoverable credentials.
var ErrKeyMismatch = errors.New("vault: recovery envelope key id does not match the provided master key")

// ErrEmptyProbe marks a database whose records are absent or
// undecryptable under the provided master: the operator must learn
// during recovery, not during an outage.
var ErrEmptyProbe = errors.New("vault: no credential could be decrypted with the provided master key; the snapshot is unusable")

// ErrExistingDatabase marks a target that already holds an
// authoritative vault: recovery never silently replaces security
// state — the operator wipes the installation explicitly first.
var ErrExistingDatabase = errors.New("vault: the target already holds an authoritative vault database; recovery is refused — wipe the installation first")

// recoveryMAC derives the envelope MAC key from the master.
func recoveryMAC(master []byte) []byte {
	sum := sha256.Sum256(append([]byte("duckos-vault-recovery-v1:"), master...))
	return sum[:]
}

// keyIDFor mirrors openStore's fingerprint derivation so the guard
// compares the envelope key id against the provided master.
func keyIDFor(master []byte) string {
	fingerprint := sha256.Sum256(append([]byte("DuckOS/vault/key-id/v1\x00"), master...))
	return hex.EncodeToString(fingerprint[:16])
}

// ExportDatabase seals the current database for out-of-band storage.
// The output is ciphertext plus a key-id bound MAC; the master key
// itself is never part of the export.
func (s *Store) ExportDatabase() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrRecord
	}
	raw, err := json.Marshal(s.db)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, recoveryMAC(s.key))
	_, _ = mac.Write(raw)
	env := recoveryEnvelope{
		Version: RecoveryVersion,
		KeyID:   s.db.KeyID,
		Payload: raw,
		MAC:     hex.EncodeToString(mac.Sum(nil)),
	}
	out, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	// Bound the envelope like every other vault surface.
	if len(out) > state.MaxConfigBytes*2 {
		return nil, ErrRecord
	}
	return out, nil
}

// RestoreDatabase seeds a FRESH installation's vault journal from a
// recovery envelope sealed under the provided master, then proves at
// least one live credential decrypts. The caller passes the vault
// directory; it must be empty (no state.json) — an existing
// authoritative vault is refused with ErrExistingDatabase.
func RestoreDatabase(path string, master, envelope []byte) error {
	if len(master) != 32 || path == "" {
		return ErrRecord
	}
	var env recoveryEnvelope
	dec := json.NewDecoder(bytes.NewReader(envelope))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&env); err != nil {
		return fmt.Errorf("vault: recovery envelope is invalid: %w", err)
	}
	if env.Version != RecoveryVersion || len(env.Payload) == 0 {
		return errors.New("vault: recovery envelope version or payload is invalid")
	}
	mac := hmac.New(sha256.New, recoveryMAC(master))
	_, _ = mac.Write(env.Payload)
	if !hmac.Equal(mac.Sum(nil), mustHexMAC(env.MAC)) {
		return errors.New("vault: recovery envelope MAC mismatch")
	}
	var db database
	d := json.NewDecoder(bytes.NewReader(env.Payload))
	d.DisallowUnknownFields()
	if err := d.Decode(&db); err != nil || d.Decode(new(any)) != io.EOF || db.Version != 1 {
		return errors.New("vault: recovery payload is corrupt")
	}
	if db.KeyID == "" || db.KeyID != env.KeyID {
		return errors.New("vault: recovery payload key id disagrees with the envelope")
	}
	if expected := keyIDFor(master); db.KeyID != expected {
		return ErrKeyMismatch
	}
	if db.Records == nil || len(db.Records) > MaxRecords {
		return errors.New("vault: recovery payload record set is invalid")
	}
	// Fail-closed on an existing authoritative store.
	if _, err := os.Lstat(filepath.Join(path, "state.json")); err == nil {
		return ErrExistingDatabase
	}
	entries, err := os.ReadDir(path)
	if err == nil && len(entries) > 0 {
		return ErrExistingDatabase
	}
	// Seed the journal with the restored ciphertext; the state store's
	// own validation re-decrypts every record under the master before
	// the baseline commits, so a corrupt payload cannot persist.
	keyID := db.KeyID
	validate := func(raw json.RawMessage) error {
		_, err := decodeDatabase(bytes.Clone(master), keyID, raw)
		return err
	}
	persistent, err := state.Open(path, env.Payload, validate)
	if err != nil {
		return fmt.Errorf("vault: restored database does not seed: %w", err)
	}
	// The journal holds an exclusive writer flock: it must be released
	// before the proof store opens.
	if err := persistent.Close(); err != nil {
		return fmt.Errorf("vault: restored journal close failed: %w", err)
	}
	// Prove recovery through the normal open path: decodeDatabase
	// inside openStore decrypts every record; the probe then requires
	// at least one live (non-tombstoned) credential.
	store, err := openStore(path, bytes.Clone(master))
	if err != nil {
		return fmt.Errorf("vault: restored database does not open: %w", err)
	}
	defer store.Close()
	alive := 0
	tombstoned := map[string]bool{}
	for _, t := range store.db.Tombstones {
		tombstoned[t.Reference.Revision] = true
	}
	for _, rec := range store.db.Records {
		if tombstoned[rec.Reference.Revision] {
			continue // a tombstoned credential is not recoverable state
		}
		if secret, err := Open(store.key, rec.Reference, rec.Envelope); err == nil {
			secret.Clear()
			alive++
			break
		}
	}
	if alive == 0 {
		return ErrEmptyProbe
	}
	return nil
}

// mustHexMAC decodes the envelope MAC; an invalid encoding fails the
// MAC comparison by producing a nil result.
func mustHexMAC(s string) []byte {
	out, err := hex.DecodeString(s)
	if err != nil {
		return nil
	}
	return out
}
