package chaskybot

import (
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

// The server's limits for an inline keyboard (G18).
const (
	MaxKeyboardRows          = 10
	MaxKeyboardButtonsPerRow = 8
	MaxKeyboardButtons       = 50
	MaxButtonTextRunes       = 64
	MaxCallbackDataBytes     = 64
	MaxButtonURLBytes        = 2048
)

// Codes the server answers to a keyboard it refuses. The SDK refuses the same
// keyboards first, with a *UsageError whose message starts with the code.
const (
	DescReplyMarkupInvalid  = "REPLY_MARKUP_INVALID"
	DescCallbackDataTooLong = "CALLBACK_DATA_TOO_LONG"
	DescButtonURLInvalid    = "BUTTON_URL_INVALID"
)

// InlineKeyboardButton carries exactly one of CallbackData (a tap reaches the
// bot as a CallbackQuery) or URL (an https link the client opens; the bot is
// not told). Build it with CallbackButton or URLButton.
type InlineKeyboardButton struct {
	// Text is 1 to 64 characters after trimming spaces.
	Text string
	// CallbackData is 1 to 64 BYTES, not characters. Two buttons may carry the
	// same data.
	CallbackData string
	// URL is absolute https, with a host and no user or password, up to 2048
	// bytes.
	URL string
}

// InlineKeyboardMarkup is rows of buttons, top to bottom: 1 to 10 rows, 1 to 8
// buttons a row, 50 in all.
type InlineKeyboardMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton
}

// CallbackButton is a button whose tap reaches the bot carrying data.
func CallbackButton(text, data string) InlineKeyboardButton {
	return InlineKeyboardButton{Text: text, CallbackData: data}
}

// URLButton is a button that opens an https link.
func URLButton(text, link string) InlineKeyboardButton {
	return InlineKeyboardButton{Text: text, URL: link}
}

// Row groups buttons into one row of a keyboard.
func Row(buttons ...InlineKeyboardButton) []InlineKeyboardButton {
	return buttons
}

// InlineKeyboard builds a keyboard from its rows, top to bottom:
//
//	chaskybot.InlineKeyboard(
//		chaskybot.Row(chaskybot.CallbackButton("Yes", "vote:yes"), chaskybot.CallbackButton("No", "vote:no")),
//		chaskybot.Row(chaskybot.URLButton("Results", "https://example.com/poll")),
//	)
//
// It is checked when sent (Validate), before any request.
func InlineKeyboard(rows ...[]InlineKeyboardButton) *InlineKeyboardMarkup {
	return &InlineKeyboardMarkup{InlineKeyboard: rows}
}

// Validate refuses a keyboard the server would answer 400 to, in the server's
// own order and with its code: REPLY_MARKUP_INVALID for the shape (rows,
// buttons, text, exactly one of CallbackData and URL), CALLBACK_DATA_TOO_LONG
// for data over 64 bytes, BUTTON_URL_INVALID for a URL that is not absolute
// https with a host and no credentials. The error is a *UsageError.
func (m *InlineKeyboardMarkup) Validate() error {
	if m == nil || len(m.InlineKeyboard) == 0 || len(m.InlineKeyboard) > MaxKeyboardRows {
		return keyboardError(DescReplyMarkupInvalid, fmt.Sprintf("a keyboard has 1 to %d rows", MaxKeyboardRows))
	}
	total := 0
	for _, row := range m.InlineKeyboard {
		if len(row) == 0 || len(row) > MaxKeyboardButtonsPerRow {
			return keyboardError(DescReplyMarkupInvalid, fmt.Sprintf("a row has 1 to %d buttons", MaxKeyboardButtonsPerRow))
		}
		total += len(row)
		if total > MaxKeyboardButtons {
			return keyboardError(DescReplyMarkupInvalid, fmt.Sprintf("a keyboard has at most %d buttons", MaxKeyboardButtons))
		}
		for _, button := range row {
			if err := button.validate(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b InlineKeyboardButton) validate() error {
	text := strings.TrimSpace(b.Text)
	if text == "" || utf8.RuneCountInString(text) > MaxButtonTextRunes {
		return keyboardError(DescReplyMarkupInvalid, fmt.Sprintf("a button's text has 1 to %d characters", MaxButtonTextRunes))
	}
	// An empty value counts as absent, as on the server.
	hasCallback, hasURL := b.CallbackData != "", b.URL != ""
	if hasCallback == hasURL {
		return keyboardError(DescReplyMarkupInvalid, fmt.Sprintf("button %q needs exactly one of CallbackData and URL", b.Text))
	}
	if hasCallback {
		if len(b.CallbackData) > MaxCallbackDataBytes {
			return keyboardError(DescCallbackDataTooLong,
				fmt.Sprintf("CallbackData is %d bytes; the limit is %d", len(b.CallbackData), MaxCallbackDataBytes))
		}
		return nil
	}
	if len(b.URL) > MaxButtonURLBytes {
		return keyboardError(DescButtonURLInvalid, fmt.Sprintf("a button's URL has at most %d bytes", MaxButtonURLBytes))
	}
	parsed, err := url.Parse(b.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.Hostname() == "" || parsed.User != nil {
		return keyboardError(DescButtonURLInvalid, fmt.Sprintf("%q must be https, with a host and no user or password", b.URL))
	}
	return nil
}

func keyboardError(code, why string) error {
	return &UsageError{Message: code + ": " + why}
}

// Wire shapes: Telegram's names, and only the field each button uses (G18,
// M1).
type wireKeyboard struct {
	InlineKeyboard [][]wireButton `json:"inline_keyboard"`
}

type wireButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
	URL          string `json:"url,omitempty"`
}

func (m *InlineKeyboardMarkup) toWire() wireKeyboard {
	rows := make([][]wireButton, 0, len(m.InlineKeyboard))
	for _, row := range m.InlineKeyboard {
		buttons := make([]wireButton, 0, len(row))
		for _, b := range row {
			buttons = append(buttons, wireButton(b))
		}
		rows = append(rows, buttons)
	}
	return wireKeyboard{InlineKeyboard: rows}
}

// toMarkup: a missing or empty keyboard is no keyboard.
func (w *wireKeyboard) toMarkup() *InlineKeyboardMarkup {
	if w == nil || len(w.InlineKeyboard) == 0 {
		return nil
	}
	rows := make([][]InlineKeyboardButton, 0, len(w.InlineKeyboard))
	for _, row := range w.InlineKeyboard {
		buttons := make([]InlineKeyboardButton, 0, len(row))
		for _, b := range row {
			buttons = append(buttons, InlineKeyboardButton(b))
		}
		rows = append(rows, buttons)
	}
	return &InlineKeyboardMarkup{InlineKeyboard: rows}
}
