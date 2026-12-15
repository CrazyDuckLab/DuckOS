package network

import "context"

// PPPController converges the systemd/xl2tpd runtime onto a rendered
// PPP artifact set. It is a bounded privileged operation, injected
// into the managed routing adapter; the adapter never shells out on
// its own. Implementations must be idempotent and must treat the
// artifact maps as the single source of truth.
type PPPController interface {
	// Reconcile (re)starts the services every next-artifact needs
	// and stops the services that only the before-set owned. For
	// PPPoE that is the per-provider duckos-wan-*.service unit;
	// for L2TP the shared xl2tpd daemon is restarted so autodial
	// re-dials every LAC. Called only when the artifact set
	// actually changed.
	Reconcile(ctx context.Context, before, next map[string]string) error
	// Verify bounds the post-apply check: every service the next
	// artifact set requires is reported active by the init system.
	// Tunnel establishment is asynchronous and belongs to
	// observation, not to the transaction verdict.
	Verify(ctx context.Context, next map[string]string) error
}

// PPPSecretsWriter publishes dialer credentials from the vault into
// pppd's secret lookup file. The writer runs before any service
// restart and receives requests derived from the candidate; plaintext
// never crosses the adapter boundary in either direction.
type PPPSecretsWriter interface {
	WriteSecrets(ctx context.Context, requests []PPPSecretRequest) error
}
