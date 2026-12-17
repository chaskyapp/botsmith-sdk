package chaskybot

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const smithToken = "bsmt1_0123456789abcdef0123456789abcdef_Zz9-_AaZz9-_AaZz9-_AaZz9-_AaZz9-_AaZz9-_AaZ"

func TestTokenSegment(t *testing.T) {
	if got := tokenSegment(smithToken); got != smithToken {
		t.Errorf("an organization bot's token travels as is, got %q", got)
	}
	if got := tokenSegment("bot:b1:00"); got != "botbot:b1:00" {
		t.Errorf("a personal token keeps the bot prefix, got %q", got)
	}
}

// Every call of an organization bot, a multipart document included, goes to
// <base>/<token>/<method> and never to <base>/bot<token>/<method>.
func TestSmithTokenPathOnEveryCall(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":"m1","chat":{"id":"atria:channel:c1","type":"group"}}}`))
	}))
	defer server.Close()

	c, err := NewClient(Options{Token: smithToken, BaseURL: server.URL, AllowInsecureTransport: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := c.SendMessage(ctx, SendMessageParams{ChatID: "atria:channel:c1", Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendDocument(ctx, SendDocumentParams{ChatID: "atria:channel:c1", Document: FileFromBytes("a.txt", []byte("x"))}); err != nil {
		t.Fatal(err)
	}
	want := []string{"/" + smithToken + "/sendMessage", "/" + smithToken + "/sendDocument"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Errorf("paths = %v, want %v", paths, want)
	}
}

// A token that is not the configured one (a rotation) is still hidden, and so
// is a segment of an organization bot.
func TestRedactionCoversSmithSegments(t *testing.T) {
	other := "bsmt1_ffffffffffffffffffffffffffffffff_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	for _, text := range []string{
		"Post \"http://x/api/v1/" + other + "/getUpdates\": refused",
		"Post \"http://x/api/v1/" + strings.ToUpper(other) + "/getUpdates\": refused",
	} {
		got := redactText(text, smithToken)
		if strings.Contains(strings.ToLower(got), "ffffffff") {
			t.Errorf("segment leaked: %s", got)
		}
	}
	if got := redactText("url /"+smithToken+"/x", smithToken); strings.Contains(got, "0123456789abcdef") {
		t.Errorf("configured token leaked: %s", got)
	}
}

// An organization bot's server takes the emoji and rejects a 0x key (G17); a
// personal bot's takes the key. What either refuses is refused locally.
func TestReactionFor(t *testing.T) {
	const thumbs = "👍🏽"
	cases := []struct{ token, in, want string }{
		{smithToken, thumbs, thumbs},
		{smithToken, "0x1F44D 0x1F3FD", thumbs},
		{smithToken, "0x2764 0xFE0F", "❤️"},
		{smithToken, "", ""},
		{"bot:b1:00", thumbs, "0x1F44D 0x1F3FD"},
		{"bot:b1:00", "0x1F44D", "0x1F44D"},
		{"bot:b1:00", "", ""},
	}
	for _, c := range cases {
		got, err := reactionFor(c.token, c.in)
		if err != nil || got != c.want {
			t.Errorf("reactionFor(%.6s, %q) = %q, %v; want %q", c.token, c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"0x1f44d", "‮", strings.Repeat("a", 17)} {
		if _, err := reactionFor(smithToken, bad); err == nil || !strings.Contains(err.Error(), DescInvalidCodePoint) {
			t.Errorf("an organization bot must refuse %q locally, got %v", bad, err)
		}
	}
}
