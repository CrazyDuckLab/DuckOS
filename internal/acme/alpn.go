// acme/alpn.go: TLS-ALPN-01 challenge responder (RFC 8737). The
// responder answers ClientHellos that offer the "acme-tls/1" protocol
// with a short-lived self-signed certificate carrying the
// id-pe-acmeIdentifier extension (1.3.6.1.5.5.7.1.31, critical) whose
// value is SHA-256(keyAuthorization) — exactly what the CA validates.
//
// Binding :443 requires CAP_NET_BIND_SERVICE, which the
// zero-capability Agent must never hold: the listener is expected to
// arrive pre-bound (systemd socket activation) and is served through
// ServeTLSOnListener. The responder itself never binds.
package acme

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"
)

// ALPNProtocol is the RFC 8737 application-layer protocol negotiation
// token.
const ALPNProtocol = "acme-tls/1"

// acmeIdentifierOID is id-pe-acmeIdentifier (RFC 8737 §3).
var acmeIdentifierOID = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 1, 31}

// defaultChallengeTTL bounds how long a registered challenge stays
// servable; the CA validates within this window.
const defaultChallengeTTL = 10 * time.Minute

type alpnChallenge struct {
	keyAuth  string
	deadline time.Time
}

// ALPNResponder holds the live TLS-ALPN-01 challenges.
type ALPNResponder struct {
	mu   sync.Mutex
	live map[string]alpnChallenge // key: lowercased identifier
}

// NewALPNResponder wires the responder.
func NewALPNResponder() *ALPNResponder {
	return &ALPNResponder{live: map[string]alpnChallenge{}}
}

// SetChallenge registers the key authorization for one identifier.
func (r *ALPNResponder) SetChallenge(identifier, keyAuth string, ttl time.Duration) {
	if r == nil || identifier == "" || keyAuth == "" {
		return
	}
	if ttl <= 0 {
		ttl = defaultChallengeTTL
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.live[strings.ToLower(strings.TrimSuffix(identifier, "."))] = alpnChallenge{keyAuth: keyAuth, deadline: time.Now().Add(ttl)}
}

// ClearChallenge removes a consumed or failed challenge.
func (r *ALPNResponder) ClearChallenge(identifier string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.live, strings.ToLower(strings.TrimSuffix(identifier, ".")))
}

// Wired reports whether the responder is attached to a manager.
func (r *ALPNResponder) Wired() bool { return r != nil }

// challengeCert builds the RFC 8737 challenge certificate: self-signed
// ES256 with the critical acmeIdentifier extension carrying
// SHA-256(keyAuthorization).
func challengeCert(keyAuth string) (tls.Certificate, error) {
	if keyAuth == "" {
		return tls.Certificate{}, errors.New("acme: empty key authorization")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	sum := sha256.Sum256([]byte(keyAuth))
	ident, err := asn1.Marshal(sum[:])
	if err != nil {
		return tls.Certificate{}, err
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "acme-tls-01"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		ExtraExtensions: []pkix.Extension{
			{Id: acmeIdentifierOID, Critical: true, Value: ident},
		},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, nil
}

// TLSConfig returns the responder's tls.Config. GetConfigForClient
// enforces the RFC 8737 contract: ALPN must offer acme-tls/1, the SNI
// must match a live challenge, and only the challenge certificate is
// served. Non-ACME ClientHellos are refused (this listener is for the
// challenge only).
func (r *ALPNResponder) TLSConfig() *tls.Config {
	return &tls.Config{
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			if !offersALPN(hello) {
				return nil, errors.New("acme: client did not offer acme-tls/1")
			}
			name := strings.ToLower(strings.TrimSuffix(hello.ServerName, "."))
			if name == "" {
				return nil, errors.New("acme: client sent no SNI")
			}
			r.mu.Lock()
			ch, ok := r.live[name]
			if !ok || time.Now().After(ch.deadline) {
				if ok {
					delete(r.live, name)
				}
				r.mu.Unlock()
				return nil, errors.New("acme: no live TLS-ALPN challenge for " + name)
			}
			r.mu.Unlock()
			cert, err := challengeCert(ch.keyAuth)
			if err != nil {
				return nil, err
			}
			cfg := &tls.Config{
				Certificates: []tls.Certificate{cert},
				NextProtos:   []string{ALPNProtocol},
				MinVersion:   tls.VersionTLS12,
			}
			return cfg, nil
		},
		MinVersion: tls.VersionTLS12,
	}
}

func offersALPN(hello *tls.ClientHelloInfo) bool {
	for _, proto := range hello.SupportedProtos {
		if proto == ALPNProtocol {
			return true
		}
	}
	return false
}

// ServeTLSOnListener serves the responder on a pre-bound listener
// (systemd socket activation). It returns when the listener closes.
func (r *ALPNResponder) ServeTLSOnListener(ln net.Listener) error {
	cfg := r.TLSConfig()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer conn.Close()
			tlsConn := tls.Server(conn, cfg)
			// The handshake itself IS the challenge answer; the CA
			// closes the connection after validating the certificate.
			_ = tlsConn.Handshake()
		}()
	}
}

// pickChallengeWith selects the challenge to satisfy given the wired
// capabilities. DNS-01 wins when a provider is wired; TLS-ALPN-01 when
// the responder is attached; HTTP-01 needs no wiring (the Agent host
// serves the answers).
func pickChallengeWith(authz Authorization, dnsWired, alpnWired bool) (Challenge, ChallengeKind, error) {
	var http01 *Challenge
	for i := range authz.Challenges {
		ch := authz.Challenges[i]
		switch {
		case ch.Kind == ChallengeDNS01 && dnsWired:
			return ch, ChallengeDNS01, nil
		case ch.Kind == ChallengeTLSALPN01 && alpnWired:
			return ch, ChallengeTLSALPN01, nil
		case ch.Kind == ChallengeHTTP01 && http01 == nil:
			http01 = &authz.Challenges[i]
		}
	}
	if http01 != nil {
		return *http01, ChallengeHTTP01, nil
	}
	return Challenge{}, "", fmt.Errorf("acme: no satisfiable challenge offered for %s (dns: %v, tls-alpn: %v)",
		authz.Identifier.Value, dnsWired, alpnWired)
}
