package chaskybot

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The server's rules for a keyboard (BK1 of botapi-botones), checked locally so
// a refused keyboard never costs a request (G18). The conformance cases pin the
// callback data boundary; this test pins the rest of the table.
func TestKeyboardValidateMirrorsTheServer(t *testing.T) {
	yes := CallbackButton("Yes", "vote:yes")
	row := func(n int) []InlineKeyboardButton {
		buttons := make([]InlineKeyboardButton, n)
		for i := range buttons {
			buttons[i] = CallbackButton("b", "d")
		}
		return buttons
	}
	rows := func(n int, r []InlineKeyboardButton) [][]InlineKeyboardButton {
		out := make([][]InlineKeyboardButton, n)
		for i := range out {
			out[i] = r
		}
		return out
	}
	refused := map[string]struct {
		markup *InlineKeyboardMarkup
		code   string
	}{
		"nil":             {nil, DescReplyMarkupInvalid},
		"no rows":         {InlineKeyboard(), DescReplyMarkupInvalid},
		"empty row":       {InlineKeyboard(Row()), DescReplyMarkupInvalid},
		"11 rows":         {InlineKeyboard(rows(11, Row(yes))...), DescReplyMarkupInvalid},
		"9 in a row":      {InlineKeyboard(row(9)), DescReplyMarkupInvalid},
		"51 buttons":      {InlineKeyboard(append(rows(6, row(8)), row(3))...), DescReplyMarkupInvalid},
		"blank text":      {InlineKeyboard(Row(CallbackButton("   ", "x"))), DescReplyMarkupInvalid},
		"65 characters":   {InlineKeyboard(Row(CallbackButton(strings.Repeat("é", 65), "x"))), DescReplyMarkupInvalid},
		"both":            {InlineKeyboard(Row(InlineKeyboardButton{Text: "b", CallbackData: "x", URL: "https://a.b"})), DescReplyMarkupInvalid},
		"neither":         {InlineKeyboard(Row(InlineKeyboardButton{Text: "b"})), DescReplyMarkupInvalid},
		"data in bytes":   {InlineKeyboard(Row(CallbackButton("Yes", strings.Repeat("é", 33)))), DescCallbackDataTooLong},
		"http":            {InlineKeyboard(Row(URLButton("L", "http://example.com"))), DescButtonURLInvalid},
		"javascript":      {InlineKeyboard(Row(URLButton("L", "javascript:alert(1)"))), DescButtonURLInvalid},
		"tel":             {InlineKeyboard(Row(URLButton("L", "tel:+15551234"))), DescButtonURLInvalid},
		"no host":         {InlineKeyboard(Row(URLButton("L", "https://"))), DescButtonURLInvalid},
		"relative":        {InlineKeyboard(Row(URLButton("L", "/relative"))), DescButtonURLInvalid},
		"credentials":     {InlineKeyboard(Row(URLButton("L", "https://user:pw@example.com"))), DescButtonURLInvalid},
		"over 2048 bytes": {InlineKeyboard(Row(URLButton("L", "https://example.com/"+strings.Repeat("a", 2048)))), DescButtonURLInvalid},
	}
	for name, c := range refused {
		t.Run(name, func(t *testing.T) {
			err := c.markup.Validate()
			var usage *UsageError
			if !errors.As(err, &usage) || !strings.HasPrefix(usage.Message, c.code+":") {
				t.Fatalf("want a UsageError starting with %s, got %v", c.code, err)
			}
		})
	}

	full := append(rows(5, row(8)), row(6), Row(yes), Row(yes), Row(yes), Row(yes)) // 10 rows, 50 buttons
	if err := InlineKeyboard(full...).Validate(); err != nil {
		t.Fatalf("a keyboard at every limit was refused: %v", err)
	}
	edge := InlineKeyboard(Row(CallbackButton(strings.Repeat("👍", 64), strings.Repeat("x", 64)), URLButton("Docs", "https://example.com/a?b=c#d")))
	if err := edge.Validate(); err != nil {
		t.Fatalf("64 characters and 64 bytes were refused: %v", err)
	}
}

// sendDocument carries the keyboard as a text field holding the JSON object,
// and refuses a bad one before any request.
func TestSendDocumentCarriesTheKeyboard(t *testing.T) {
	requests := 0
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("not multipart: %v", err)
		}
		sent = r.FormValue("reply_markup")
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":"m1","chat":{"id":"c1","type":"private"},"date":1,"text":""}}`)
	}))
	defer srv.Close()
	client, err := NewClient(Options{Token: "t", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	doc := FileFromBytes("a.bin", []byte{1, 2, 3})
	ctx := context.Background()

	if _, err := client.SendDocument(ctx, SendDocumentParams{ChatID: "c1", Document: doc, ReplyMarkup: InlineKeyboard(Row(CallbackButton("Yes", "vote:yes")))}); err != nil {
		t.Fatal(err)
	}
	if want := `{"inline_keyboard":[[{"text":"Yes","callback_data":"vote:yes"}]]}`; sent != want {
		t.Fatalf("reply_markup: want %s, got %s", want, sent)
	}
	_, err = client.SendDocument(ctx, SendDocumentParams{ChatID: "c1", Document: doc, ReplyMarkup: InlineKeyboard(Row(URLButton("L", "http://x.y")))})
	if err == nil || !strings.HasPrefix(err.Error(), DescButtonURLInvalid) {
		t.Fatalf("want %s, got %v", DescButtonURLInvalid, err)
	}
	if err := client.AnswerCallbackQuery(ctx, AnswerCallbackQueryParams{CallbackQueryID: "cq", Text: strings.Repeat("x", 201)}); err == nil || !strings.HasPrefix(err.Error(), "TEXT_TOO_LONG") {
		t.Fatalf("want TEXT_TOO_LONG, got %v", err)
	}
	if requests != 1 {
		t.Fatalf("refused calls must not reach the server: %d requests", requests)
	}
}

// The edits refuse what the server would refuse, before any request: an empty
// text and a keyboard out of bounds. A nil keyboard is a removal, not one of
// them.
func TestEditsRefuseBeforeAnyRequest(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":"m1","chat":{"id":"c1","type":"private"},"date":1,"text":"x"}}`)
	}))
	defer srv.Close()
	client, err := NewClient(Options{Token: "t", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := client.EditMessageText(ctx, EditMessageTextParams{ChatID: "c1", MessageID: "m1"}); err == nil {
		t.Fatal("an empty text must be refused")
	}
	empty := &InlineKeyboardMarkup{}
	if _, err := client.EditMessageText(ctx, EditMessageTextParams{ChatID: "c1", MessageID: "m1", Text: "x", ReplyMarkup: empty}); err == nil || !strings.HasPrefix(err.Error(), DescReplyMarkupInvalid) {
		t.Fatalf("want %s, got %v", DescReplyMarkupInvalid, err)
	}
	bad := InlineKeyboard(Row(URLButton("L", "http://x.y")))
	if _, err := client.EditMessageReplyMarkup(ctx, EditMessageReplyMarkupParams{ChatID: "c1", MessageID: "m1", ReplyMarkup: bad}); err == nil || !strings.HasPrefix(err.Error(), DescButtonURLInvalid) {
		t.Fatalf("want %s, got %v", DescButtonURLInvalid, err)
	}
	if requests != 0 {
		t.Fatalf("refused edits must not reach the server: %d requests", requests)
	}
	if _, err := client.EditMessageReplyMarkup(ctx, EditMessageReplyMarkupParams{ChatID: "c1", MessageID: "m1"}); err != nil {
		t.Fatalf("removing the keyboard: %v", err)
	}
}
