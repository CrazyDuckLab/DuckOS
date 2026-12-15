// acme/http_transport.go: RFC 8555-conformant HTTP transport for the
// ACME client. Implements JWS ES256 POST-as-GET (RFC 8555 §6.2),
// nonce acquisition with Replay-Nonce capture and badNonce retry
// (§6.4), and the directory/order/authorization/challenge lifecycle
// against a real ACME server. The account key stays in the host
// process: it is used for signing only and is never logged, never
// embedded in a URL, and never serialized outside the key file.
package acme

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// HTTPTransport is the real RFC 8555 transport. All calls serialize
// on one mutex: a server nonce is single-use (§6.5), so concurrent
// requests must not race the nonce cache or the account KID.
type HTTPTransport struct {
	// HTTP is the client used for every call; zero value gets a
	// bounded default.
	HTTP *http.Client
	mu   sync.Mutex
	// accountKey signs every JWS; set via SetAccountKey. It is never
	// logged or serialized.
	accountKey *ecdsa.PrivateKey
	// kid is the account Key-ID assigned at registration.
	kid string
	// nonce cache: one server nonce per POST, refreshed from
	// Replay-Nonce headers and the newNonce endpoint.
	nonce string
}

// NewHTTPTransport wires the real transport with bounded defaults.
func NewHTTPTransport() *HTTPTransport {
	return &HTTPTransport{HTTP: &http.Client{Timeout: 20 * time.Second}}
}

// SetAccountKey installs the ES256 signing key.
func (t *HTTPTransport) SetAccountKey(key *ecdsa.PrivateKey) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.accountKey = key
}

// SetKID installs the account Key-ID returned by NewAccount.
func (t *HTTPTransport) SetKID(kid string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.kid = kid
}

// KID returns the account Key-ID.
func (t *HTTPTransport) KID() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.kid
}

// KeyAuthorization derives the RFC 8555 §8.1 key authorization for a
// challenge token from the held account key (RFC 7638 thumbprint).
func (t *HTTPTransport) KeyAuthorization(token string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.accountKey == nil {
		return ""
	}
	pub, ok := t.accountKey.Public().(*ecdsa.PublicKey)
	if !ok {
		return ""
	}
	return KeyAuthorization(token, JWKThumbprint(pub))
}

func (t *HTTPTransport) client() *http.Client {
	if t.HTTP == nil {
		return http.DefaultClient
	}
	return t.HTTP
}

// jwkLocked returns the public JWK members. Coordinates are
// fixed-width (RFC 7518 §6.2.1): a leading-zero coordinate must
// still encode as 32 bytes.
func (t *HTTPTransport) jwkLocked() (map[string]string, error) {
	if t.accountKey == nil {
		return nil, errors.New("acme: account key is not set")
	}
	pub, ok := t.accountKey.Public().(*ecdsa.PublicKey)
	if !ok {
		return nil, errors.New("acme: account key is not ECDSA")
	}
	return JWKMap(pub), nil
}

// jwsBody is one flattened JWS request body.
type jwsBody struct {
	Payload   string `json:"payload"`
	Protected string `json:"protected"`
	Signature string `json:"signature"`
}

// signJWSLocked produces an ES256 flattened JWS. Pre-registration
// requests embed the public JWK; everything after uses the account
// KID (RFC 8555 §6.2). Caller holds t.mu.
func (t *HTTPTransport) signJWSLocked(payload []byte, url string, embedKey bool) ([]byte, error) {
	if t.accountKey == nil {
		return nil, errors.New("acme: account key is not set")
	}
	protected := map[string]any{
		"alg":   "ES256",
		"nonce": t.nonce,
		"url":   url,
	}
	if embedKey {
		jwk, err := t.jwkLocked()
		if err != nil {
			return nil, err
		}
		protected["jwk"] = jwk
	} else {
		if t.kid == "" {
			return nil, errors.New("acme: account KID is not set")
		}
		protected["kid"] = t.kid
	}
	protJSON, err := json.Marshal(protected)
	if err != nil {
		return nil, err
	}
	protB64 := b64url(protJSON)
	payB64 := b64url(payload)
	digest := sha256.Sum256([]byte(protB64 + "." + payB64))
	r, s, err := ecdsa.Sign(rand.Reader, t.accountKey, digest[:])
	if err != nil {
		return nil, err
	}
	// ECDSA JWS signatures are r||s, each zero-padded to the curve
	// size (32 bytes for P-256).
	const keyBytes = 32
	sig := make([]byte, keyBytes*2)
	r.FillBytes(sig[:keyBytes])
	s.FillBytes(sig[keyBytes:])
	body, err := json.Marshal(jwsBody{Payload: payB64, Protected: protB64, Signature: b64url(sig)})
	if err != nil {
		return nil, err
	}
	return body, nil
}

// acmePost performs one JWS POST (POST and POST-as-GET). The
// Replay-Nonce header of every answer refreshes the cache; a badNonce
// rejection (§6.4) is retried exactly once with the fresh nonce. The
// transport mutex is held for the whole call: a nonce is single-use,
// so concurrent callers must not sign with the same cached value.
func (t *HTTPTransport) acmePost(ctx context.Context, url string, payload []byte, embedKey bool) (*http.Response, []byte, error) {
	client := t.client()
	t.mu.Lock()
	defer t.mu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		body, err := t.signJWSLocked(payload, url, embedKey)
		if err != nil {
			return nil, nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Content-Type", "application/jose+json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, nil, err
		}
		if newNonce := resp.Header.Get("Replay-Nonce"); newNonce != "" {
			t.nonce = newNonce
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		closeErr := resp.Body.Close()
		if readErr != nil {
			return resp, nil, readErr
		}
		if resp.StatusCode == http.StatusBadRequest && isBadNonce(data) && attempt == 0 {
			continue
		}
		return resp, data, closeErr
	}
	return nil, nil, errors.New("acme: badNonce retry exhausted")
}

// isBadNonce detects the RFC 8555 badNonce problem type.
func isBadNonce(body []byte) bool {
	var prob struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(body, &prob) != nil {
		return false
	}
	return strings.HasSuffix(prob.Type, ":badNonce")
}

// getJSON fetches a JSON document with bounded read.
func (t *HTTPTransport) getJSON(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := t.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("acme: GET answered HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// GetDirectory fetches the ACME directory.
func (t *HTTPTransport) GetDirectory(dirURL string) (DirectoryEntry, error) {
	var d DirectoryEntry
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := t.getJSON(ctx, dirURL, &d); err != nil {
		return DirectoryEntry{}, err
	}
	if d.NewNonce == "" || d.NewAccount == "" || d.NewOrder == "" {
		return DirectoryEntry{}, errors.New("acme: directory is incomplete")
	}
	return d, nil
}

// NewNonce primes the nonce cache: directory fetch, then HEAD on the
// newNonce endpoint capturing Replay-Nonce.
func (t *HTTPTransport) NewNonce(dirURL string) error {
	d, err := t.GetDirectory(dirURL)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodHead, d.NewNonce, nil)
	if err != nil {
		return err
	}
	resp, err := t.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	nonce := resp.Header.Get("Replay-Nonce")
	if nonce == "" {
		return errors.New("acme: server did not supply a Replay-Nonce")
	}
	t.mu.Lock()
	t.nonce = nonce
	t.mu.Unlock()
	return nil
}

// NewAccount registers a new account (embedded JWK per RFC 8555
// §7.3) and installs the returned KID for all later calls. Re-running
// it with the same key and onlyReturnExisting=false recovers the
// existing account URL (§7.3.1), which is how identity survives a
// restart without a persisted binding.
func (t *HTTPTransport) NewAccount(dirURL string, contact []string) (Account, error) {
	d, err := t.GetDirectory(dirURL)
	if err != nil {
		return Account{}, err
	}
	t.mu.Lock()
	needNonce := t.nonce == ""
	t.mu.Unlock()
	if needNonce {
		if err := t.NewNonce(dirURL); err != nil {
			return Account{}, err
		}
	}
	payload, err := json.Marshal(map[string]any{
		"termsOfServiceAgreed": true,
		"contact":              contact,
		"onlyReturnExisting":   false,
	})
	if err != nil {
		return Account{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, data, err := t.acmePost(ctx, d.NewAccount, payload, true)
	if err != nil {
		return Account{}, err
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return Account{}, fmt.Errorf("acme: NewAccount answered HTTP %d", resp.StatusCode)
	}
	var acc Account
	if err := json.Unmarshal(data, &acc); err != nil {
		return Account{}, err
	}
	acc.URL = resp.Header.Get("Location")
	t.SetKID(acc.URL)
	return acc, nil
}

// NewOrder creates a certificate order for the identifiers. The
// order URL arrives in the Location header (§7.4) and is stored in
// Order.URL.
func (t *HTTPTransport) NewOrder(dirURL, accountURL string, domains []string) (Order, error) {
	d, err := t.GetDirectory(dirURL)
	if err != nil {
		return Order{}, err
	}
	if t.KID() == "" {
		return Order{}, errors.New("acme: account KID is not set")
	}
	t.mu.Lock()
	needNonce := t.nonce == ""
	t.mu.Unlock()
	if needNonce {
		if err := t.NewNonce(dirURL); err != nil {
			return Order{}, err
		}
	}
	idents := make([]map[string]string, 0, len(domains))
	for _, dom := range domains {
		idents = append(idents, map[string]string{"type": "dns", "value": dom})
	}
	payload, err := json.Marshal(map[string]any{"identifiers": idents})
	if err != nil {
		return Order{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, data, err := t.acmePost(ctx, d.NewOrder, payload, false)
	if err != nil {
		return Order{}, err
	}
	if resp.StatusCode != http.StatusCreated {
		return Order{}, fmt.Errorf("acme: NewOrder answered HTTP %d", resp.StatusCode)
	}
	var o Order
	if err := json.Unmarshal(data, &o); err != nil {
		return Order{}, err
	}
	if o.URL == "" {
		o.URL = resp.Header.Get("Location")
	}
	return o, nil
}

// GetOrder fetches the current order state (POST-as-GET).
func (t *HTTPTransport) GetOrder(orderURL string) (Order, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, data, err := t.acmePost(ctx, orderURL, []byte{}, false)
	if err != nil {
		return Order{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Order{}, fmt.Errorf("acme: order answered HTTP %d", resp.StatusCode)
	}
	var o Order
	if err := json.Unmarshal(data, &o); err != nil {
		return Order{}, err
	}
	if o.URL == "" {
		o.URL = orderURL
	}
	return o, nil
}

// GetAuthorization fetches one authorization document with its
// challenge list (POST-as-GET, RFC 8555 §7.5).
func (t *HTTPTransport) GetAuthorization(authzURL string) (Authorization, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, data, err := t.acmePost(ctx, authzURL, []byte{}, false)
	if err != nil {
		return Authorization{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Authorization{}, fmt.Errorf("acme: authorization answered HTTP %d", resp.StatusCode)
	}
	var authz Authorization
	if err := json.Unmarshal(data, &authz); err != nil {
		return Authorization{}, err
	}
	return authz, nil
}

// TriggerChallenge POSTs the empty JSON payload to a challenge URL
// (RFC 8555 §7.5.1), asking the server to start validation.
func (t *HTTPTransport) TriggerChallenge(challengeURL string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, _, err := t.acmePost(ctx, challengeURL, []byte{}, false)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		return fmt.Errorf("acme: challenge trigger answered HTTP %d", resp.StatusCode)
	}
	return nil
}

// FinalizeOrder submits the CSR (base64url DER) to the order's
// finalize URL (RFC 8555 §7.4).
func (t *HTTPTransport) FinalizeOrder(finalizeURL, csrB64url string) (Order, error) {
	payload, err := json.Marshal(map[string]string{"csr": csrB64url})
	if err != nil {
		return Order{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, data, err := t.acmePost(ctx, finalizeURL, payload, false)
	if err != nil {
		return Order{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Order{}, fmt.Errorf("acme: Finalize answered HTTP %d", resp.StatusCode)
	}
	var o Order
	if err := json.Unmarshal(data, &o); err != nil {
		return Order{}, err
	}
	return o, nil
}

// DownloadCert fetches the issued certificate chain (POST-as-GET).
func (t *HTTPTransport) DownloadCert(certURL string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, data, err := t.acmePost(ctx, certURL, []byte{}, false)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("acme: cert download answered HTTP %d", resp.StatusCode)
	}
	return data, nil
}

// Revoke posts the DER certificate to the directory's revokeCert
// endpoint (RFC 8555 §7.6): {"certificate": base64url(DER)}.
func (t *HTTPTransport) Revoke(revokeCertURL string, certDER []byte, reason int) error {
	payload, err := json.Marshal(map[string]any{
		"certificate": b64url(certDER),
		"reason":      reason,
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, _, err := t.acmePost(ctx, revokeCertURL, payload, false)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("acme: Revoke answered HTTP %d", resp.StatusCode)
	}
	return nil
}
