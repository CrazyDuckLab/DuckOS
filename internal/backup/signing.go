// backup/signing.go: the per-host backup signing key.
//
// Backups are tamper-evident: every envelope is signed with a
// Ed25519 key pair generated on this installation at first export.
// This is an integrity signature, not a release signature — the
// release signing material never lives on a router. The private
// seed is stored 0600 under the agent state directory; the public
// half sits next to it so an operator can pin a known-good key
// before a restore.
package backup

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SigningKeyFileName is the 0600 private seed file.
const SigningKeyFileName = "backup-signing.key"

// SigningPubFileName is the 0644 public half.
const SigningPubFileName = "backup-signing.pub"

// SigningKeyPair is the loaded or freshly created key material.
type SigningKeyPair struct {
	Private ed25519.PrivateKey
	Public  ed25519.PublicKey
	// Created reports whether this call generated the pair.
	Created bool
}

// LoadOrCreateSigningKey loads the installation's signing pair or
// generates it. The directory must be private (0700, agent-owned);
// the private seed is written 0600 and the public half 0644.
func LoadOrCreateSigningKey(dir string) (*SigningKeyPair, error) {
	if dir == "" {
		return nil, errors.New("backup: signing key directory is required")
	}
	st, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("backup: signing key dir: %w", err)
	}
	if !st.IsDir() || st.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("backup: signing key dir must be private")
	}
	privPath := filepath.Join(dir, SigningKeyFileName)
	if seed, err := os.ReadFile(privPath); err == nil {
		return loadSigningKeyPair(seed)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("backup: read signing key: %w", err)
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("backup: generate signing key: %w", err)
	}
	seed := priv.Seed()
	if err := os.WriteFile(privPath, []byte(hex.EncodeToString(seed)), 0o600); err != nil {
		return nil, fmt.Errorf("backup: write signing key: %w", err)
	}
	pubPath := filepath.Join(dir, SigningPubFileName)
	if err := os.WriteFile(pubPath, []byte(hex.EncodeToString(priv.Public().(ed25519.PublicKey))), 0o644); err != nil {
		return nil, fmt.Errorf("backup: write signing public key: %w", err)
	}
	return loadSigningKeyPair([]byte(hex.EncodeToString(seed)))
}

func loadSigningKeyPair(seedHex []byte) (*SigningKeyPair, error) {
	line := strings.TrimSpace(string(seedHex))
	if len(line) != ed25519.SeedSize*2 {
		return nil, errors.New("backup: signing seed has an unexpected length")
	}
	seed, err := hex.DecodeString(line)
	if err != nil {
		return nil, fmt.Errorf("backup: signing seed is not hex: %w", err)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return &SigningKeyPair{Private: priv, Public: priv.Public().(ed25519.PublicKey)}, nil
}

// Signer returns the builder-compatible signing function.
func (k *SigningKeyPair) Signer() Signer {
	return func(manifestJSON []byte) ([]byte, error) {
		return ed25519.Sign(k.Private, manifestJSON), nil
	}
}

// Verifier returns the envelope verifier for this installation's
// key pair.
func (k *SigningKeyPair) Verifier() Ed25519Verifier {
	return Ed25519Verifier{Public: k.Public}
}
