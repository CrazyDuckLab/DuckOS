//go:build !linux

// agent/ppp_secrets_other.go: honest unsupported stub for the
// vault-backed pppd secret-file publisher (ppp_secrets_linux.go).
// Writing pppd secrets for a Linux dialer is Linux-only; the writer
// refuses instead of pretending.
package agent

import (
	"context"
	"errors"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

// PPPSecretFileWriter mirrors the Linux writer's shape so the
// neutral composition root compiles; it refuses every write.
type PPPSecretFileWriter struct {
	Secrets *VaultLifecycle
}

// WriteSecrets refuses honestly.
func (w *PPPSecretFileWriter) WriteSecrets(context.Context, []network.PPPSecretRequest) error {
	return errors.New("ppp: secret publishing requires Linux")
}
