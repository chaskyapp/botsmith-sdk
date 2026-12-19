package chaskybot

import (
	"net/http"
	"testing"
	"time"
)

const deliveryBody = `{
	"update_id": 41,
	"message": {
		"message_id": "m41",
		"from": {"id": "u1", "name": "Ana", "is_bot": false},
		"chat": {"id": "atria:ch:6f1d2c9e-3b7a-4c55-9a10-0d2f4b8e7a11", "type": "group", "title": "Ops"},
		"date": 1795800089,
		"text": "hola"
	}
}`

// A delivery decodes into the same Update the polling loop hands a handler:
// message.date is Unix seconds on the wire and a time.Time in the Update, which
// is exactly what decoding straight into Update got wrong.
func TestParseUpdateMapsADeliveryLikeThePoll(t *testing.T) {
	u, err := ParseUpdate([]byte(deliveryBody))
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != 41 || u.Message == nil || u.Message.Text != "hola" {
		t.Fatalf("update = %+v", u)
	}
	if want := time.Unix(1795800089, 0).UTC(); !u.Message.Date.Equal(want) {
		t.Errorf("date = %v, want %v", u.Message.Date, want)
	}
	if u.Message.Chat.ID != "atria:ch:6f1d2c9e-3b7a-4c55-9a10-0d2f4b8e7a11" {
		t.Errorf("chat id = %q, want it as it arrived", u.Message.Chat.ID)
	}
	if b := u.Message.From.IsBot; b == nil || *b {
		t.Errorf("from.is_bot = %v, want false", b)
	}
	if string(u.Raw) != deliveryBody {
		t.Errorf("Raw is not the body as received")
	}
}

func TestParseUpdateRejectsWhatIsNotAnUpdate(t *testing.T) {
	if _, err := ParseUpdate([]byte(`not json`)); err == nil {
		t.Fatal("want an error for a body that is not JSON")
	}
}

// An unset secret must never accept an unsigned request: both empty would
// otherwise compare equal.
func TestVerifyWebhookSecret(t *testing.T) {
	with := func(v string) http.Header {
		h := http.Header{}
		if v != "" {
			h.Set("x-chasky-bot-api-secret-token", v) // any case reaches it
		}
		return h
	}
	cases := []struct {
		name   string
		header http.Header
		secret string
		want   bool
	}{
		{"matches", with("s3cret"), "s3cret", true},
		{"differs", with("other"), "s3cret", false},
		{"longer", with("s3cret-and-more"), "s3cret", false},
		{"header missing", with(""), "s3cret", false},
		{"secret empty", with("s3cret"), "", false},
		{"both empty", with(""), "", false},
	}
	for _, c := range cases {
		if got := VerifyWebhookSecret(c.header, c.secret); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if WebhookSecretHeader != "X-Chasky-Bot-Api-Secret-Token" {
		t.Errorf("WebhookSecretHeader = %q", WebhookSecretHeader)
	}
}
