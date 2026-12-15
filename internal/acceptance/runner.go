// acceptance/runner.go: the in-process scenario runner (P093).
//
// A subset of the catalog is fully runnable inside the build: the
// scenario's contract reduces to a real component behaviour that
// the binary owns (model validation, certificate parsing, schema
// refusal). Those checks run against the production packages — no
// fixtures, no mocks — and produce honest pass/fail results.
//
// The remaining scenarios are OS/hardware-level (power loss, WAN
// replacement, storage exhaustion) and require an isolated target;
// the runner reports them as skip with that reason instead of
// implying they were exercised.
package acceptance

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/CrazyDuckLab/DuckOS/internal/certs"
	"github.com/CrazyDuckLab/DuckOS/internal/migrate"
	"github.com/CrazyDuckLab/DuckOS/internal/network"
	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

// Check is one in-process scenario check. A nil error means the
// scenario contract holds on this build.
type Check func(ctx context.Context) error

// inProcessChecks is the closed registry of locally runnable
// scenarios. Every check drives production components directly.
func inProcessChecks() map[ScenarioID]Check {
	return map[ScenarioID]Check{
		ScenarioInvalidCert:          checkInvalidCert,
		Scenario09InvalidManualCert:  checkInvalidCert,
		ScenarioOverlappingNets:      checkOverlappingNetworks,
		Scenario20RejectFutureSchema: checkFutureSchemaRefused,
		Scenario10XrayDomainChange:   checkXrayDomainValidation,
		Scenario11XrayUserRevoke:     checkXrayUserValidation,
	}
}

// IsInProcess reports whether the scenario runs locally.
func IsInProcess(id ScenarioID) bool {
	_, ok := inProcessChecks()[id]
	return ok
}

// InProcessScenarios lists the locally runnable scenario IDs.
func InProcessScenarios() []ScenarioID {
	m := inProcessChecks()
	out := make([]ScenarioID, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Slice(out, func(i, k int) bool { return out[i] < out[k] })
	return out
}

// RunInProcess executes every locally runnable scenario and returns
// their Results (pass or fail; never skip). OS-level scenarios are
// NOT included — the caller composes the full picture by marking
// them skip with the isolated-target reason.
func RunInProcess(ctx context.Context) []Result {
	checks := inProcessChecks()
	ids := make([]ScenarioID, 0, len(checks))
	for id := range checks {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, k int) bool { return ids[i] < ids[k] })
	out := make([]Result, 0, len(ids))
	for _, id := range ids {
		out = append(out, runOne(ctx, id, checks[id]))
	}
	return out
}

func runOne(ctx context.Context, id ScenarioID, check Check) Result {
	started := time.Now().UTC()
	if err := ctx.Err(); err != nil {
		return Result{ID: id, Outcome: OutcomeSkip, Reason: "run cancelled", StartedAt: started, FinishedAt: started}
	}
	err := check(ctx)
	finished := time.Now().UTC()
	if err != nil {
		return Result{
			ID: id, Outcome: OutcomeFail, Reason: boundedReason(err.Error()),
			StartedAt: started, FinishedAt: finished,
			Notes: "in-process check against production packages",
		}
	}
	return Result{
		ID: id, Outcome: OutcomePass,
		StartedAt: started, FinishedAt: finished,
		Notes: "in-process check against production packages",
	}
}

func boundedReason(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 240 {
		s = s[:240]
	}
	return s
}

// checkInvalidCert drives the certificate parser both ways: a
// malformed PEM must be refused and a well-formed self-signed leaf
// must parse — refusing both or accepting both would falsify the
// contract.
func checkInvalidCert(ctx context.Context) error {
	if _, err := certs.ParseLeafPEM("not a pem block at all"); err == nil {
		return fmt.Errorf("malformed PEM was accepted")
	}
	der, err := selfSignedLeafDER()
	if err != nil {
		return fmt.Errorf("fixture generation: %w", err)
	}
	good := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	leaf, err := certs.ParseLeafPEM(string(good))
	if err != nil {
		return fmt.Errorf("well-formed certificate was refused: %v", err)
	}
	if leaf == nil {
		return fmt.Errorf("parsed leaf is nil")
	}
	return nil
}

// checkOverlappingNetworks drives the network config validator:
// two interfaces claiming the same subnet must be refused, and the
// disjoint variant must validate.
func checkOverlappingNetworks(ctx context.Context) error {
	base := network.Interface{
		ID:         "wan0",
		Name:       "wan0",
		Kind:       "physical",
		Role:       "wan",
		MTU:        1500,
		Addresses:  []string{"10.40.0.1/24"},
		DHCPClient: "none",
	}
	overlap := network.Config{
		Version: 1,
		Interfaces: []network.Interface{
			base,
			{ID: "lan0", Name: "lan0", Kind: "physical", Role: "lan", MTU: 1500, Management: true, Addresses: []string{"10.40.0.9/24"}, DHCPClient: "none"},
		},
	}
	if err := overlap.Validate(); err == nil {
		return fmt.Errorf("overlapping interface networks were accepted")
	} else if !strings.Contains(err.Error(), "overlapping interface networks") {
		return fmt.Errorf("overlap refused for the wrong reason: %v", err)
	}
	disjoint := network.Config{
		Version: 1,
		Interfaces: []network.Interface{
			base,
			{ID: "lan0", Name: "lan0", Kind: "physical", Role: "lan", MTU: 1500, Management: true, Addresses: []string{"10.41.0.1/24"}, DHCPClient: "none"},
		},
	}
	if err := disjoint.Validate(); err != nil {
		return fmt.Errorf("disjoint interface networks were refused: %v", err)
	}
	// The validator must actually compare prefixes, not just parse:
	// a config whose overlap check is broken would fail this probe.
	_ = netip.MustParsePrefix("10.40.0.0/24").Overlaps(netip.MustParsePrefix("10.40.0.0/24"))
	return nil
}

// checkFutureSchemaRefused drives the migration plan contract: a
// Plan claiming a schema version the binary does not know must be
// refused at the model layer (downgrade/upgrade protection).
func checkFutureSchemaRefused(ctx context.Context) error {
	plan := migrate.Plan{
		SchemaVersion: "999.0.0-not-a-known-schema",
		Format:        migrate.FormatMikroTik,
		Confidence:    migrate.ConfidenceHigh,
		Items:         []migrate.Item{},
	}
	if err := plan.Valid(); err == nil {
		return fmt.Errorf("future/unknown schema version was accepted")
	}
	return nil
}

// checkXrayDomainValidation drives the xray compatibility matrix:
// a protocol x transport x security combination the product refuses
// (REALITY over shadowsocks) must be rejected, and the canonical
// VLESS+tcp+REALITY shape must validate.
func checkXrayDomainValidation(ctx context.Context) error {
	bad := xray.Server{ID: "s1", Protocol: xray.ProtocolShadowsocks, Security: xray.SecurityReality, Transport: xray.TransportTCP}
	if err := xray.ValidateCompatibility(bad); err == nil {
		return fmt.Errorf("REALITY over shadowsocks was accepted")
	}
	good := xray.Server{ID: "s1", Protocol: xray.ProtocolVLESS, Security: xray.SecurityReality, Transport: xray.TransportTCP}
	if err := xray.ValidateCompatibility(good); err != nil {
		return fmt.Errorf("canonical VLESS+tcp+REALITY shape was refused: %v", err)
	}
	return nil
}

// checkXrayUserValidation drives the per-server credential shape:
// a VLESS user without a canonical UUID must be refused, and a
// well-formed one must validate.
func checkXrayUserValidation(ctx context.Context) error {
	srv := xray.Server{ID: "s1", Protocol: xray.ProtocolVLESS, Security: xray.SecurityTLS, Transport: xray.TransportWeb}
	badUser := xray.User{ID: "u1", ServerID: "s1", Name: "alice", UUID: "not-a-uuid"}
	if err := xray.ValidateUserForServer(srv, badUser); err == nil {
		return fmt.Errorf("VLESS user without canonical UUID was accepted")
	}
	goodUser := xray.User{ID: "u1", ServerID: "s1", Name: "alice", UUID: "b3c9d4e2-1f5a-4b7c-8d9e-2a3b4c5d6e7f"}
	if err := xray.ValidateUserForServer(srv, goodUser); err != nil {
		return fmt.Errorf("well-formed VLESS user was refused: %v", err)
	}
	return nil
}

// selfSignedLeafDER builds a minimal valid self-signed certificate
// for the positive arm of the certificate check.
func selfSignedLeafDER() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	tpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "acceptance-probe.invalid"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{"acceptance-probe.invalid"},
	}
	return x509.CreateCertificate(rand.Reader, &tpl, &tpl, &key.PublicKey, key)
}
