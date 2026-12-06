package chaskybot

import "testing"

// The three refusals of bot-to-bot. The SDK decides by code (§10.1): a 403
// from a send is never retried and a 503 is, which is exactly what PAUSED and
// UNAVAILABLE need (G20). The constants are for the author's own handling.
func TestBotToBotDescriptions(t *testing.T) {
	for got, want := range map[string]string{
		DescBotToBotNotAllowed:  "BOT_TO_BOT_NOT_ALLOWED",
		DescBotToBotPaused:      "BOT_TO_BOT_PAUSED",
		DescBotToBotUnavailable: "BOT_TO_BOT_UNAVAILABLE",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// PAUSED is a business error of that one send: never retried, never terminal.
// UNAVAILABLE is transient: retried with the same key, like any 5xx.
func TestBotToBotClassification(t *testing.T) {
	paused := &APIError{Code: 403, Description: DescBotToBotPaused, Method: "sendMessage"}
	if got := classify(paused, sourceCall); got != classBusiness {
		t.Errorf("PAUSED on a send classified %v, want business", got)
	}
	unavailable := &APIError{Code: 503, Description: DescBotToBotUnavailable, Method: "sendMessage"}
	if got := classify(unavailable, sourceCall); got != classTransient {
		t.Errorf("UNAVAILABLE on a send classified %v, want transient", got)
	}
}
