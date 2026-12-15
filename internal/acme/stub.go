// acme/stub.go: deterministic in-memory Transport implementing the
// full RFC 8555 lifecycle for tests and for the registry-only mode
// (no wired directory). The runtime swaps it for the real HTTP
// transport at configuration time.
package acme

import (
	"crypto/sha256"
	"time"
)

// StubTransport is a deterministic, in-
// memory Transport suitable for tests and
// for the initial integration. The runtime
// swaps it for a real ACME HTTP client.
type StubTransport struct {
	Directory    DirectoryEntry
	Account      Account
	Order        Order
	Authz        Authorization
	Finalized    Order
	Cert         []byte
	RevokeCalled bool
	RevokeDER    []byte
	kid          string
	// SetError, when non-nil, is returned
	// by every method.
	SetError error
}

func (s *StubTransport) GetDirectory(_ string) (DirectoryEntry, error) {
	if s.SetError != nil {
		return DirectoryEntry{}, s.SetError
	}
	d := s.Directory
	if d.NewNonce == "" {
		d = DirectoryEntry{
			NewNonce:   "https://acme.test/nonce",
			NewAccount: "https://acme.test/acct",
			NewOrder:   "https://acme.test/order",
			RevokeCert: "https://acme.test/revoke",
		}
	}
	return d, nil
}

func (s *StubTransport) NewNonce(_ string) error { return s.SetError }

func (s *StubTransport) NewAccount(_ string, contact []string) (Account, error) {
	if s.SetError != nil {
		return Account{}, s.SetError
	}
	if s.Account.URL == "" {
		s.Account = Account{URL: "https://acme.test/account/1", Contact: contact, CreatedAt: time.Now().UTC(), Status: "valid"}
	}
	return s.Account, nil
}

func (s *StubTransport) SetKID(kid string) { s.kid = kid }
func (s *StubTransport) KID() string       { return s.kid }

func (s *StubTransport) NewOrder(_ string, _ string, domains []string) (Order, error) {
	if s.SetError != nil {
		return Order{}, s.SetError
	}
	if s.Order.URL == "" {
		s.Order = Order{
			URL:         "https://acme.test/order/1",
			Domains:     domains,
			Status:      "pending",
			CreatedAt:   time.Now().UTC(),
			Expires:     time.Now().Add(1 * time.Hour).UTC(),
			FinalizeURL: "https://acme.test/finalize/1",
			AuthzURLs:   []string{"https://acme.test/authz/1"},
		}
	}
	if s.Authz.Challenges == nil {
		s.Authz = Authorization{
			Status:     "pending",
			Identifier: Identifier{Type: "dns", Value: domains[0]},
			Challenges: []Challenge{{URL: "https://acme.test/chal/1", Kind: ChallengeHTTP01, Token: "tok-1", Status: "pending"}},
		}
	}
	return s.Order, nil
}

func (s *StubTransport) GetOrder(orderURL string) (Order, error) {
	if s.SetError != nil {
		return Order{}, s.SetError
	}
	if s.Finalized.URL != "" {
		return s.Finalized, nil
	}
	return s.Order, nil
}

func (s *StubTransport) GetAuthorization(authzURL string) (Authorization, error) {
	return s.Authz, s.SetError
}

func (s *StubTransport) TriggerChallenge(_ string) error {
	if s.SetError != nil {
		return s.SetError
	}
	s.Authz.Status = "valid"
	return nil
}

func (s *StubTransport) FinalizeOrder(_ string, _ string) (Order, error) {
	if s.SetError != nil {
		return Order{}, s.SetError
	}
	if s.Finalized.URL == "" {
		s.Finalized = s.Order
		s.Finalized.Status = "valid"
		s.Finalized.CertURL = "https://acme.test/cert/1"
	}
	return s.Finalized, nil
}

func (s *StubTransport) DownloadCert(_ string) ([]byte, error) {
	return s.Cert, s.SetError
}

func (s *StubTransport) Revoke(_ string, der []byte, _ int) error {
	if s.SetError != nil {
		return s.SetError
	}
	s.RevokeCalled = true
	s.RevokeDER = der
	return nil
}

// KeyAuthorization gives the stub deterministic challenge answers so
// the manager's DNS-01 path is exercisable without a real key.
func (s *StubTransport) KeyAuthorization(token string) string {
	h := sha256.Sum256([]byte("stub:" + token))
	return KeyAuthorization(token, b64url(h[:]))
}
