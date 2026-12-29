// Package conformance runs the shared conformance cases against the Go SDK.
//
// The cases in ../../conformance/cases are data shared by all three SDKs; only
// this runner is Go's. Where the TypeScript runner is a CLI, this is a test,
// because that is what a Go developer runs. Same cases, same verdicts,
// different shape — §3 of ../../docs/01-organization.md.
package conformance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type ExpectedRequest struct {
	Method string `json:"method"`
	// Path is the path only, without a query string.
	Path string `json:"path"`
	// Query is partially matched, like Body; values compare as strings.
	Query   map[string]any    `json:"query"`
	Body    map[string]any    `json:"body"`
	Headers map[string]string `json:"headers"`
	// WaitedAtLeastMs: this request must arrive at least this long after the
	// previous one did, measured arrival to arrival (G11).
	WaitedAtLeastMs *int `json:"waitedAtLeastMs"`
}

type CannedResponse struct {
	Status         int    `json:"status"`
	Body           any    `json:"body"`
	TransportError string `json:"transportError"`
	DelayMs        int    `json:"delayMs"`
	// RawBody is sent verbatim as application/octet-stream instead of a JSON
	// body: the media store an attachment's url points at (G14).
	RawBody *string `json:"rawBody"`
}

type Exchange struct {
	Expect  ExpectedRequest `json:"expect"`
	Respond CannedResponse  `json:"respond"`
	// Repeat marks the last exchange as the idle steady state: a live bot keeps
	// long-polling, and those polls are correct behaviour rather than surplus.
	Repeat bool `json:"repeat"`
}

type HandlerSpec struct {
	Kind             string  `json:"kind"`
	ThrowOnUpdateIds []int64 `json:"throwOnUpdateIds"`
	ReplyText        string  `json:"replyText"`
	// MentionBack: reply mentioning everyone the update mentioned (G12).
	MentionBack bool `json:"mentionBack"`
	// Commands: each name is a command that replies with its text (G13).
	Commands map[string]string `json:"commands"`
	// RecordAttachments registers an attachment handler that records what it
	// received; DownloadAttachments makes it download each one too (G14).
	RecordAttachments   bool `json:"recordAttachments"`
	DownloadAttachments bool `json:"downloadAttachments"`
	// ReplyDocument: reply with a document of this many bytes instead of a
	// text (G15).
	ReplyDocument *struct {
		FileName string `json:"fileName"`
		Bytes    int64  `json:"bytes"`
		Caption  string `json:"caption"`
	} `json:"replyDocument"`
	// AudioList: create an audio list for the message and add a file of this
	// many bytes to it (G21).
	AudioList *struct {
		Name            string `json:"name"`
		Title           string `json:"title"`
		DurationSeconds int    `json:"durationSeconds"`
		FileName        string `json:"fileName"`
		Bytes           int64  `json:"bytes"`
	} `json:"audioList"`
	// ReadHistory: read the chat's whole history with the SDK's page walker,
	// pages of Limit (G16).
	ReadHistory *struct {
		Limit int `json:"limit"`
	} `json:"readHistory"`
	// React: react to the message with this string, through the SDK's
	// reaction method (G17). A pointer: the empty string is a valid reaction.
	React *string `json:"react"`
	// ReplyKeyboard: the text reply carries this keyboard, given in wire
	// names and built with the SDK's helpers (G18).
	ReplyKeyboard []wireButtonsRow `json:"replyKeyboard"`
	// OriginUpdateID: the reply, text or document, carries this update id.
	OriginUpdateID int64 `json:"originUpdateId"`
	// ReplyInboxID and ReplyLang: the text reply carries them through the
	// SDK's reply options.
	ReplyInboxID string `json:"replyInboxId"`
	ReplyLang    string `json:"replyLang"`
	// Calls: on each text, these organization-bot calls in order; their
	// results go to assert.callsSeen.
	Calls []BotCall `json:"calls"`
	// RecordMessages: the text handler records each message it receives, in
	// wire names, for assert.messagesSeen (G10).
	RecordMessages bool `json:"recordMessages"`
	// RecordCallbacks registers a callback handler that records what it
	// received (G18).
	RecordCallbacks bool `json:"recordCallbacks"`
	// AnswerCallback registers a callback handler that answers every tap once
	// with this (G18).
	AnswerCallback *struct {
		Text      string `json:"text"`
		ShowAlert bool   `json:"showAlert"`
	} `json:"answerCallback"`
	// EditCallback registers a callback handler that edits the tapped
	// message once per tap (G18): the text and the keyboard with Text, only
	// the keyboard without it. No Keyboard removes it.
	EditCallback *struct {
		Text     *string          `json:"text"`
		Keyboard []wireButtonsRow `json:"keyboard"`
	} `json:"editCallback"`
	// MyCommands: on each text, these calls in order, through the bot's
	// command-menu methods (G19). Each failure is reported and the next call
	// still runs.
	MyCommands []MyCommandsCall `json:"myCommands"`
}

// BotCall is one organization-bot call, with its arguments in wire names.
// Method is sendNote (the client, to chat_id or else the update's chat), note
// (the event shortcut) or findChats (the bot's retrying method).
type BotCall struct {
	Method         string `json:"method"`
	ChatID         string `json:"chat_id"`
	Text           string `json:"text"`
	InboxID        string `json:"inbox_id"`
	OriginUpdateID int64  `json:"origin_update_id"`
	SuggestedReply bool   `json:"suggested_reply"`
	Email          string `json:"email"`
	Phone          string `json:"phone"`
}

// MyCommandsCall is one call to the command menu, with its arguments in wire
// names (G19).
type MyCommandsCall struct {
	Method string `json:"method"`
	// Commands is nil when the case leaves it out; the SDK sends [] anyway.
	Commands []struct {
		Command     string `json:"command"`
		Description string `json:"description"`
	} `json:"commands"`
	Scope *struct {
		Type string `json:"type"`
	} `json:"scope"`
	LanguageCode string `json:"language_code"`
}

type Assertions struct {
	BotStopped  *bool `json:"botStopped"`
	HandlerRuns []struct {
		UpdateID int64 `json:"updateId"`
		Times    int   `json:"times"`
	} `json:"handlerRuns"`
	// Management: the id of the bot a facade call reports having created.
	CreatedBotID string `json:"createdBotId"`
	// Management: the revealed token must come back from the call itself and
	// appear in none of the listed places.
	SecretReturnedOnce string   `json:"secretReturnedOnce"`
	SecretNotIn        []string `json:"secretNotIn"`
	// ResultContains: each VALUE must appear in what the calls returned. Never a
	// field name, which is idiomatic per language.
	ResultContains []string `json:"resultContains"`
	ErrorsReported []struct {
		Code *int `json:"code"`
		// Management codes are strings, not numbers.
		ManagementCode string `json:"managementCode"`
		Retryable      *bool  `json:"retryable"`
		AccessLost     *bool  `json:"accessLost"`
		// Contains is how a case names a local error, which has no code (G15).
		Contains    string `json:"contains"`
		NotContains string `json:"notContains"`
	} `json:"errorsReported"`
	// ErrorsReportedCount: exactly this many errors were reported, no more.
	// errorsReported matches by position and never counts, so "reported once"
	// needs this (G7).
	ErrorsReportedCount *int `json:"errorsReportedCount"`
	Warnings            []struct {
		Contains string `json:"contains"`
	} `json:"warnings"`
	// SecondStartRejected: the second Start failed locally, with no request (G1).
	SecondStartRejected *bool `json:"secondStartRejected"`
	// StoppedWithinMs: Stop returned within this budget (G8).
	StoppedWithinMs *int `json:"stoppedWithinMs"`
	// AttachmentsSeen: every run of the attachment handler, compared exactly
	// after {baseUrl} is substituted (G14).
	AttachmentsSeen json.RawMessage `json:"attachmentsSeen"`
	// HistorySeen: every history read, in order, compared exactly (G16).
	HistorySeen json.RawMessage `json:"historySeen"`
	// MessagesSeen: every message the text handler received, in order,
	// compared exactly (G10).
	MessagesSeen json.RawMessage `json:"messagesSeen"`
	// CallbacksSeen: every run of the callback handler, in order, compared
	// exactly (G18).
	CallbacksSeen json.RawMessage `json:"callbacksSeen"`
	// CommandsSeen: every list GetMyCommands returned, in order, in wire
	// names, compared exactly (G19).
	CommandsSeen json.RawMessage `json:"commandsSeen"`
	// CallsSeen: the result of every call that succeeded, in order, compared
	// exactly.
	CallsSeen json.RawMessage `json:"callsSeen"`
}

type ManagementCall struct {
	Method string         `json:"method"`
	Args   map[string]any `json:"args"`
}

type Case struct {
	ID              string `json:"id"`
	ContractVersion string `json:"contractVersion"`
	Guarantee       string `json:"guarantee"`
	Title           string `json:"title"`
	Why             string `json:"why"`
	// Kind is empty for runtime cases.
	Kind  string           `json:"kind"`
	Calls []ManagementCall `json:"calls"`
	Bot   struct {
		Transport string `json:"transport"`
		Options   struct {
			Limit          int `json:"limit"`
			TimeoutSeconds int `json:"timeoutSeconds"`
		} `json:"options"`
		Handler HandlerSpec `json:"handler"`
		// Token is the credential the case runs with; empty means the
		// personal test token. {token} in a path or a notContains stands for
		// it, so an organization bot's case can name a bsmt1_ token.
		Token string `json:"token"`
		// StartTwice asks the runner to call Start a second time (G1).
		StartTwice bool `json:"startTwice"`
	} `json:"bot"`
	Exchanges []Exchange `json:"exchanges"`
	Assert    Assertions `json:"assert"`
	Run       struct {
		TimeoutMs int `json:"timeoutMs"`
		// StopAfterMs replaces the normal wait: sleep, then Stop and measure (G8).
		StopAfterMs int `json:"stopAfterMs"`
	} `json:"run"`
}

// ObservedRequest is a request as the fake actually saw it.
type ObservedRequest struct {
	Method  string
	Path    string
	Headers map[string]string
	Body    any
	// ReceivedAt is when the fake read the request, for waitedAtLeastMs.
	ReceivedAt time.Time
}

// LoadCases reads every case, sorted, so failures are reported in a stable
// order across runs and across languages.
func LoadCases(dir string) ([]Case, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".json" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	cases := make([]Case, 0, len(names))
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		var c Case
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, err
		}
		cases = append(cases, c)
	}
	return cases, nil
}

// wireButtonsRow is one row of a keyboard as a case gives it, in wire names.
type wireButtonsRow []struct {
	Text         string  `json:"text"`
	CallbackData string  `json:"callback_data"`
	URL          *string `json:"url"`
}
