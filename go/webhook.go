package chaskybot

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
)

// WebhookSecretHeader is the header that carries the secret token on a
// webhook delivery (§11).
const WebhookSecretHeader = "X-Chasky-Bot-Api-Secret-Token"

// ParseUpdate reads the body of a webhook delivery: one update, in exactly the
// shape of one element of getUpdates' result. It returns the same Update the
// polling loop would hand a handler, with Raw set to a copy of body (G10).
func ParseUpdate(body []byte) (Update, error) {
	var w wireUpdate
	if err := json.Unmarshal(body, &w); err != nil {
		return Update{}, fmt.Errorf("chaskybot: the webhook body is not an update: %w", err)
	}
	raw := make(json.RawMessage, len(body))
	copy(raw, body)
	return w.toUpdate(raw), nil
}

// VerifyWebhookSecret reports whether the delivery carries the secret you
// registered, comparing in constant time. It is false when either the secret or
// the header is empty: an unset secret must never accept an unsigned request.
func VerifyWebhookSecret(h http.Header, secret string) bool {
	got := h.Get(WebhookSecretHeader)
	if secret == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(secret)) == 1
}
