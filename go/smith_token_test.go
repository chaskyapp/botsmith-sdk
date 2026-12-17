package chaskybot

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

// origin_update_id goes out only when set, as a number in JSON and as a text
// field in the form; a negative one is refused before any request.
func TestOriginUpdateID(t *testing.T) {
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer server.Close()
	c, err := NewClient(Options{Token: smithToken, BaseURL: server.URL, AllowInsecureTransport: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, _ = c.SendMessage(ctx, SendMessageParams{ChatID: "inbox:conv:c1", Text: "hi", OriginUpdateID: 9007199254740993})
	_, _ = c.SendMessage(ctx, SendMessageParams{ChatID: "inbox:conv:c1", Text: "hi"})
	_ = c.SetMessageReactionWith(ctx, "inbox:conv:c1", "m1", "👍", ReactionOptions{OriginUpdateID: 7})
	_ = c.SetMessageReaction(ctx, "inbox:conv:c1", "m1", "👍")
	_, _ = c.SendDocument(ctx, SendDocumentParams{ChatID: "inbox:conv:c1", Document: FileFromBytes("a.txt", []byte("x")), OriginUpdateID: 11})
	if len(bodies) != 5 {
		t.Fatalf("expected 5 requests, got %d", len(bodies))
	}
	for i, want := range []string{`"origin_update_id":9007199254740993`, "", `"origin_update_id":7`, ""} {
		has := strings.Contains(bodies[i], "origin_update_id")
		if want == "" && has || want != "" && !strings.Contains(bodies[i], want) {
			t.Errorf("request %d = %s, want %q", i, bodies[i], want)
		}
	}
	if !strings.Contains(bodies[3], `"reaction":"👍"`) {
		t.Errorf("a smith reaction goes as the emoji, got %s", bodies[3])
	}
	if !strings.Contains(bodies[4], "name=\"origin_update_id\"\r\n\r\n11\r\n") {
		t.Errorf("sendDocument must carry origin_update_id as a text field, got %s", bodies[4])
	}

	before := len(bodies)
	if _, err := c.SendMessage(ctx, SendMessageParams{ChatID: "x", Text: "hi", OriginUpdateID: -1}); err == nil {
		t.Error("a negative origin_update_id must be refused")
	}
	if err := c.SetMessageReactionWith(ctx, "x", "m", "👍", ReactionOptions{OriginUpdateID: -1}); err == nil {
		t.Error("a negative origin_update_id must be refused on a reaction")
	}
	if _, err := c.SendDocument(ctx, SendDocumentParams{ChatID: "x", Document: FileFromBytes("a", []byte("x")), OriginUpdateID: -1}); err == nil {
		t.Error("a negative origin_update_id must be refused on a document")
	}
	if len(bodies) != before {
		t.Error("a refused origin_update_id must not spend a request")
	}
}

// Every code an organization bot's server adds is a business error: never
// retried and never stops the bot (G7, §10.2). A 403 stops a poll only.
func TestSmithErrorsAreBusinessErrors(t *testing.T) {
	for _, d := range []struct {
		code        int
		description string
	}{
		{400, DescChatIDInvalid}, {400, DescMethodNotSupportedOnSurface}, {400, DescMethodNotSupportedForSmith},
		{403, DescSmithCapabilityNotGranted}, {403, DescSmithLoopPaused}, {403, DescSmithsDisabled},
		{403, DescSmithsNotAvailable}, {403, DescSmithsExternalDisabled}, {400, DescSmithArchived},
		{400, DescInboxIDRequired}, {409, DescMaildeskReplyIdempotencyConflict},
	} {
		err := &APIError{Code: d.code, Description: d.description, Method: "sendMessage"}
		if got := classify(err, sourceCall); got != classBusiness {
			t.Errorf("%s: class %v, want business", d.description, got)
		}
	}
	// The search limit is a 429: transient like any, waited out by its retry_after.
	limited := &APIError{Code: 429, Description: DescSmithFindChatsRateLimited, Method: "findChats", RetryAfter: time.Second}
	if got := classify(limited, sourceCall); got != classTransient {
		t.Errorf("%s: class %v, want transient", DescSmithFindChatsRateLimited, got)
	}
	if DescInboxIDRequired != "INBOX_ID_REQUIRED" || DescSmithFindChatsRateLimited != "SMITH_FIND_CHATS_RATE_LIMITED" ||
		DescMaildeskReplyIdempotencyConflict != "MAILDESK_REPLY_IDEMPOTENCY_CONFLICT" {
		t.Error("description constants must be the server's strings")
	}
	if DescSmithLoopPaused != "SMITH_LOOP_PAUSED" || DescChatIDInvalid != "CHAT_ID_INVALID" {
		t.Error("description constants must be the server's strings")
	}
}

// What a note and a search refuse before they cost a request.
func TestNoteAndFindChatsRefuseLocally(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer server.Close()
	c, err := NewClient(Options{Token: smithToken, BaseURL: server.URL, AllowInsecureTransport: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := c.SendNote(ctx, SendNoteParams{ChatID: "inbox:thread:t", Text: ""}); err == nil {
		t.Error("a note needs a text")
	}
	if _, err := c.SendNote(ctx, SendNoteParams{ChatID: "inbox:thread:t", Text: "x", OriginUpdateID: -1}); err == nil {
		t.Error("a negative origin_update_id must be refused on a note")
	}
	if _, err := c.FindChats(ctx, FindChatsParams{}); err == nil {
		t.Error("findChats needs one of email and phone")
	}
	if _, err := c.FindChats(ctx, FindChatsParams{Email: "a@b.c", Phone: "1"}); err == nil {
		t.Error("findChats takes only one of email and phone")
	}
	if requests != 0 {
		t.Errorf("refused calls must not spend a request, got %d", requests)
	}
}
