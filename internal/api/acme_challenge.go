// api/acme_challenge.go: the HTTP-01 challenge answer surface. The
// ACME DNS provider flow needs no HTTP listener, but HTTP-01 requires
// the router to answer GET /.well-known/acme-challenge/<token> with
// the key authorization. This surface serves exactly that: a token
// registered through the agent's ACME host is answered here on the
// management listener (the operator fronts it with port-80 →
// management-port forwarding, or terminates on the same host).
// Unauthenticated by design: the challenge token is a public value
// (RFC 8555 §8.1) whose answer only validates key control.
package api

import (
	"net/http"
	"strings"
)

// acmeChallengeBase is the RFC 8555 §8.3 well-known prefix.
const acmeChallengeBase = "/.well-known/acme-challenge/"

// validChallengeToken enforces the RFC 8555 §8.3 token shape: the
// answer path serves only base64url characters (the challenge token
// is base64url of ≥128 bits of entropy, 43 characters in practice).
func validChallengeToken(token string) bool {
	if token == "" || strings.Contains(token, "/") || len(token) > 128 {
		return false
	}
	for _, r := range token {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// ServeAcmeChallenge answers GET /.well-known/acme-challenge/<token>
// with the key authorization registered by the agent's ACME host.
// Unauthenticated by design: the challenge token is a public value
// (RFC 8555 §8.1) whose answer only validates key control.
func (h *Handler) serveAcmeChallenge(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token := strings.TrimPrefix(r.URL.Path, acmeChallengeBase)
	if !validChallengeToken(token) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	answer, ok := h.engine.AcmeChallengeAnswer(r.Context(), token)
	if !ok || answer == "" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(answer))
	}
}
