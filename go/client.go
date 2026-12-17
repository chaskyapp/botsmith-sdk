package chaskybot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// Server maximums, hardcoded because the server does not publish them yet
// (request S3 in §13). When it does, these become the fallback.
const (
	MaxLimit          = 100
	MaxTimeoutSeconds = 30
	// MaxHistoryLimit is GetChatHistory's page ceiling; the server's default
	// page is 50.
	MaxHistoryLimit = 100
)

const DefaultBaseURL = "https://apiserver.chasky.io/api/v1"

type Options struct {
	Token   string
	BaseURL string
	// HTTPClient is optional. Its timeout must exceed the longest poll; leave
	// it nil to get one that does.
	HTTPClient *http.Client
	OnWarning  func(message string)
	// AllowInsecureTransport opts out of the plaintext warning (D8).
	AllowInsecureTransport bool
}

// Client is a 1:1 wrapper over the four methods. No loop, no state beyond
// configuration; safe for concurrent use.
type Client struct {
	token   string
	baseURL string
	http    *http.Client
	// transfer is http without its overall timeout, for file transfers: that
	// timeout covers the whole body, and a large file takes longer than the
	// longest poll. The context bounds these instead.
	transfer *http.Client
	warn     func(string)
}

func NewClient(opts Options) (*Client, error) {
	if opts.Token == "" {
		return nil, &UsageError{Message: "a bot token is required"}
	}
	warn := opts.OnWarning
	if warn == nil {
		warn = func(string) {}
	}
	base := strings.TrimRight(opts.BaseURL, "/")
	if base == "" {
		base = DefaultBaseURL
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		// Room for the longest poll plus latency. Cancellation is the context's
		// job, not this timeout's.
		httpClient = &http.Client{Timeout: (MaxTimeoutSeconds + 15) * time.Second}
	}

	transfer := *httpClient
	transfer.Timeout = 0
	c := &Client{token: opts.Token, baseURL: base, http: httpClient, transfer: &transfer, warn: warn}

	// D8: warn ONCE, at construction. A warning per poll is noise that ends up
	// filtered out of a grep, which is the same as no warning at all.
	if !opts.AllowInsecureTransport && isInsecure(base) {
		c.warn("baseURL uses plaintext http:// to a non-loopback host. The bot token travels in the " +
			"URL PATH, so every proxy on the way writes it down. Use https://, or set " +
			"AllowInsecureTransport to accept this.")
	}
	return c, nil
}

func (c *Client) GetMe(ctx context.Context) (Identity, error) {
	var raw wireIdentity
	if err := c.call(ctx, "getMe", struct{}{}, nil, &raw); err != nil {
		return Identity{}, err
	}
	display := raw.DisplayName
	if display == "" {
		display = raw.FirstName
	}
	return Identity{ID: raw.ID, IsBot: true, Username: raw.Username, DisplayName: display}, nil
}

type GetUpdatesParams struct {
	Offset         int64
	Limit          int
	TimeoutSeconds int
}

func (c *Client) GetUpdates(ctx context.Context, p GetUpdatesParams) ([]Update, error) {
	limit, err := c.clampLimit(p.Limit)
	if err != nil {
		return nil, err
	}
	timeout, err := c.clampTimeout(p.TimeoutSeconds)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"offset": p.Offset, "limit": limit, "timeout": timeout}

	var raw []json.RawMessage
	if err := c.call(ctx, "getUpdates", body, nil, &raw); err != nil {
		return nil, err
	}
	// A missing or malformed result is an empty batch, never a panic: the poll
	// loop must survive a server that answers something unexpected.
	updates := make([]Update, 0, len(raw))
	for _, item := range raw {
		var u wireUpdate
		if err := json.Unmarshal(item, &u); err != nil {
			// A shape this version cannot read still reaches the author, as its
			// id and raw bytes; dropping it would hide it for good (G10).
			var id struct {
				UpdateID int64 `json:"update_id"`
			}
			if json.Unmarshal(item, &id) != nil {
				continue
			}
			updates = append(updates, Update{ID: id.UpdateID, Raw: item})
			continue
		}
		updates = append(updates, u.toUpdate(item))
	}
	return updates, nil
}

type SendMessageParams struct {
	ChatID           ChatID
	Text             string
	ReplyToMessageID MessageID
	// IdempotencyKey is managed by the runtime: one per logical message, the
	// same one on every retry of THAT message. See G4.
	IdempotencyKey string
	// Mentions maps the name as it appears in Text to a user id (G12). Sent
	// only when non-empty: the server rejects a null or empty field.
	Mentions map[string]UserID
	// ReplyMarkup is the buttons under the message. Refused before any request
	// when the server would refuse it (G18); build it with InlineKeyboard.
	ReplyMarkup *InlineKeyboardMarkup
	// OriginUpdateID is the update this message answers. Only an organization
	// bot uses it, and only when set: zero leaves it out, and the SDK never
	// fills it in from the event. A negative one is refused before any request.
	OriginUpdateID UpdateID
	// InboxID is the inbox of an inbox:conv: chat, which the server requires
	// there (400 INBOX_ID_REQUIRED) and ignores elsewhere. Sent only when set.
	InboxID string
	// Lang is the language of the footer the server appends to a reply an
	// organization bot sends to an external customer (inbox or Maildesk): "es"
	// or "en", and anything else, or nothing, is Spanish. Sent only when set
	// and never checked here.
	Lang string
}

// checkOriginUpdateID refuses what the server cannot take: the field is a
// positive int64, and zero is "not set".
func checkOriginUpdateID(method string, id UpdateID) error {
	if id < 0 {
		return &UsageError{Message: fmt.Sprintf("%s: OriginUpdateID must be positive, got %d", method, id)}
	}
	return nil
}

func (c *Client) SendMessage(ctx context.Context, p SendMessageParams) (*Message, error) {
	if p.Text == "" {
		return nil, &UsageError{Message: "sendMessage requires a non-empty text"}
	}
	if err := checkOriginUpdateID("sendMessage", p.OriginUpdateID); err != nil {
		return nil, err
	}
	body := map[string]any{"chat_id": p.ChatID, "text": p.Text}
	if p.ReplyToMessageID != "" {
		body["reply_to_message_id"] = p.ReplyToMessageID
	}
	if p.OriginUpdateID > 0 {
		body["origin_update_id"] = p.OriginUpdateID
	}
	if p.InboxID != "" {
		body["inbox_id"] = p.InboxID
	}
	if p.Lang != "" {
		body["lang"] = p.Lang
	}
	if len(p.Mentions) > 0 {
		body["mentions"] = p.Mentions
	}
	if p.ReplyMarkup != nil {
		if err := p.ReplyMarkup.Validate(); err != nil {
			return nil, err
		}
		body["reply_markup"] = p.ReplyMarkup.toWire()
	}
	var headers map[string]string
	if p.IdempotencyKey != "" {
		headers = map[string]string{"Idempotency-Key": p.IdempotencyKey}
	}

	var raw wireMessage
	if err := c.call(ctx, "sendMessage", body, headers, &raw); err != nil {
		return nil, err
	}
	return raw.toMessage(), nil
}

// SendNoteParams is an internal note, or a draft reply, in an organization's
// inbox or Maildesk chat.
type SendNoteParams struct {
	ChatID ChatID
	// Text is up to 4000 characters, checked by the server.
	Text string
	// InboxID is required by the server on an inbox:conv: chat and ignored on
	// inbox:thread: and Maildesk. Sent only when set.
	InboxID string
	// OriginUpdateID is as in SendMessageParams.
	OriginUpdateID UpdateID
	// SuggestedReply marks the note as a draft reply a member can send to the
	// customer. It needs external bots allowed and the writeExternal
	// capability. Sent only when true.
	SuggestedReply bool
}

// SendNote leaves an internal note in an inbox or Maildesk chat. Only an
// organization bot can: a personal token is answered 400 BAD_REQUEST, and an
// Atria chat is 400 METHOD_NOT_SUPPORTED_ON_SURFACE.
//
// The server has no Idempotency-Key for notes, so a second request is a second
// note. Nothing in this SDK resends one: a transient failure is returned as it
// is, and whether the note arrived is for the author to check (Event.Note
// behaves the same).
func (c *Client) SendNote(ctx context.Context, p SendNoteParams) (*Note, error) {
	if p.Text == "" {
		return nil, &UsageError{Message: "sendNote requires a non-empty text"}
	}
	if err := checkOriginUpdateID("sendNote", p.OriginUpdateID); err != nil {
		return nil, err
	}
	body := map[string]any{"chat_id": p.ChatID, "text": p.Text}
	if p.InboxID != "" {
		body["inbox_id"] = p.InboxID
	}
	if p.OriginUpdateID > 0 {
		body["origin_update_id"] = p.OriginUpdateID
	}
	if p.SuggestedReply {
		body["suggested_reply"] = true
	}
	var raw wireNote
	if err := c.call(ctx, "sendNote", body, nil, &raw); err != nil {
		return nil, err
	}
	return &Note{NoteID: raw.NoteID, Chat: raw.Chat.toChat()}, nil
}

// FindChatsParams looks a customer up. Exactly one of Email and Phone is set.
type FindChatsParams struct {
	Email string
	Phone string
}

// FindChats lists the chats of the organization that belong to a customer, at
// most 20, as the id, the type and the surface and never a name, an email or a
// phone. Only an organization bot can. It is a read, so the retrying
// Bot.FindChats is safe; this raw call does not retry. Both or neither of the
// two is refused before any request. The server normalizes the values, so
// nothing else is checked here.
func (c *Client) FindChats(ctx context.Context, p FindChatsParams) ([]Chat, error) {
	if (p.Email == "") == (p.Phone == "") {
		return nil, &UsageError{Message: "findChats requires exactly one of Email and Phone"}
	}
	body := map[string]any{}
	if p.Email != "" {
		body["email"] = p.Email
	} else {
		body["phone"] = p.Phone
	}
	var raw struct {
		Chats []wireChat `json:"chats"`
	}
	if err := c.call(ctx, "findChats", body, nil, &raw); err != nil {
		return nil, err
	}
	chats := make([]Chat, 0, len(raw.Chats))
	for _, c := range raw.Chats {
		chats = append(chats, c.toChat())
	}
	return chats, nil
}

// ChatHistoryParams selects a page of a chat's history.
type ChatHistoryParams struct {
	ChatID ChatID
	// BeforeMessageID is the cursor: the page starts just before this message,
	// of the same chat. Empty starts at the newest.
	BeforeMessageID MessageID
	// Limit is 1 to 100; above 100 is clamped with a warning. Zero leaves it
	// out, and the server's default is 50.
	Limit int
}

// GetChatHistory reads one page of a chat's history, newest first. Only chats
// where the bot is an active member; in a group with history mode since_join,
// nothing from before the bot joined. To walk every page, use ChatHistoryPages.
func (c *Client) GetChatHistory(ctx context.Context, p ChatHistoryParams) (ChatHistoryPage, error) {
	body := map[string]any{"chat_id": p.ChatID}
	if p.BeforeMessageID != "" {
		body["before_message_id"] = p.BeforeMessageID
	}
	if p.Limit != 0 {
		limit, err := c.clampHistoryLimit(p.Limit)
		if err != nil {
			return ChatHistoryPage{}, err
		}
		body["limit"] = limit
	}
	var raw wireChatHistory
	if err := c.call(ctx, "getChatHistory", body, nil, &raw); err != nil {
		return ChatHistoryPage{}, err
	}
	page := ChatHistoryPage{Messages: make([]Message, 0, len(raw.Messages)), HasMore: raw.HasMore}
	for i := range raw.Messages {
		page.Messages = append(page.Messages, *raw.Messages[i].toMessage())
	}
	return page, nil
}

// HistoryPager walks a chat's history page by page; see ChatHistoryPages.
type HistoryPager struct {
	client *Client
	params ChatHistoryParams
	page   ChatHistoryPage
	err    error
	// started and done tell Next whether a request is still owed: the first
	// page always is, later ones only while the server said there are more.
	started, done bool
}

// ChatHistoryPages walks a chat's history page by page, newest first, until the
// server says there is nothing older (G16):
//
//	pager := client.ChatHistoryPages(chaskybot.ChatHistoryParams{ChatID: id})
//	for pager.Next(ctx) {
//		page := pager.Page()
//	}
//	if err := pager.Err(); err != nil { ... }
//
// The cursor of each request is the ID of the last message of the page before,
// exactly as it arrived (G9). A page shorter than the limit is not the end:
// only HasMore false is. Stop early by leaving the loop; no request is made
// for a page that is not asked for.
func (c *Client) ChatHistoryPages(p ChatHistoryParams) *HistoryPager {
	return &HistoryPager{client: c, params: p}
}

// Next fetches the following page and reports whether there is one. It returns
// false at the end of the history and on failure; Err tells which.
func (h *HistoryPager) Next(ctx context.Context) bool {
	if h.done || h.err != nil {
		return false
	}
	if h.started {
		last := len(h.page.Messages) - 1
		if last < 0 {
			// More remain but there is no message to continue from. Asking again
			// with the same cursor would loop forever on the same answer.
			h.client.warn("getChatHistory answered an empty page with has_more; the history cannot be read past it")
			h.done = true
			return false
		}
		h.params.BeforeMessageID = h.page.Messages[last].ID
	}
	h.started = true
	page, err := h.client.GetChatHistory(ctx, h.params)
	if err != nil {
		h.err = err
		return false
	}
	h.page = page
	if !page.HasMore {
		h.done = true
	}
	return true
}

// Page is the page Next just fetched.
func (h *HistoryPager) Page() ChatHistoryPage { return h.page }

// Err is the failure that ended the walk, or nil if it reached the end.
func (h *HistoryPager) Err() error { return h.err }

// SetMessageReaction leaves the bot's reaction on a message, replacing the one
// it had; an empty reaction removes it. The bot keeps at most one per message,
// and asking for the one it has changes nothing, so a retry is always safe.
//
// The reaction is converted to its code-point key here (ReactionKey), and
// refused before any request when it cannot be one (G17). An organization bot
// (a bsmt1_ token) sends the emoji itself instead: its server rejects a 0x key,
// so a canonical key is turned back into the emoji it names.
func (c *Client) SetMessageReaction(ctx context.Context, chatID ChatID, messageID MessageID, reaction string) error {
	return c.SetMessageReactionWith(ctx, chatID, messageID, reaction, ReactionOptions{})
}

// ReactionOptions are the optional parts of SetMessageReactionWith.
type ReactionOptions struct {
	// OriginUpdateID is the update this reaction answers, as in
	// SendMessageParams. Zero leaves it out.
	OriginUpdateID UpdateID
}

// SetMessageReactionWith is SetMessageReaction plus options.
func (c *Client) SetMessageReactionWith(ctx context.Context, chatID ChatID, messageID MessageID, reaction string, o ReactionOptions) error {
	key, err := reactionFor(c.token, reaction)
	if err != nil {
		return err
	}
	if err := checkOriginUpdateID("setMessageReaction", o.OriginUpdateID); err != nil {
		return err
	}
	// The key may be empty and must still go out: that is how a reaction is
	// removed.
	body := map[string]any{"chat_id": chatID, "message_id": messageID, "reaction": key}
	if o.OriginUpdateID > 0 {
		body["origin_update_id"] = o.OriginUpdateID
	}
	var ok bool
	return c.call(ctx, "setMessageReaction", body, nil, &ok)
}

// Codes the edits answer with. Neither is worth retrying (G18).
const (
	// DescMessageNotChanged: the text and the keyboard are the ones the
	// message already has, or there is no keyboard to remove.
	DescMessageNotChanged = "MESSAGE_NOT_CHANGED"
	// DescMessageCantBeEdited: EditMessageText on a message with attachments.
	DescMessageCantBeEdited = "MESSAGE_CANT_BE_EDITED"
)

// EditMessageTextParams changes the text of one of the bot's messages.
type EditMessageTextParams struct {
	ChatID    ChatID
	MessageID MessageID
	// Text is the new text, with the rules of SendMessage. The message's
	// mentions do not change.
	Text string
	// ReplyMarkup is the keyboard the message keeps. Nil **removes** the
	// keyboard, as in Telegram: an edit that should keep the buttons has to
	// send them again.
	ReplyMarkup *InlineKeyboardMarkup
}

// EditMessageText changes the text of one of the bot's messages, and its
// keyboard with it (G18). A nil ReplyMarkup removes the keyboard: the field is
// left out, never sent as a null or an empty keyboard. The message is marked
// as edited for every member.
//
// 400 MESSAGE_NOT_CHANGED when the text and the keyboard are the ones it
// already has, and 400 MESSAGE_CANT_BE_EDITED for a message with attachments.
func (c *Client) EditMessageText(ctx context.Context, p EditMessageTextParams) (*Message, error) {
	if p.Text == "" {
		return nil, &UsageError{Message: "editMessageText requires a non-empty text"}
	}
	body := map[string]any{"chat_id": p.ChatID, "message_id": p.MessageID, "text": p.Text}
	return c.edit(ctx, "editMessageText", body, p.ReplyMarkup)
}

// EditMessageReplyMarkupParams changes only the keyboard of one of the bot's
// messages.
type EditMessageReplyMarkupParams struct {
	ChatID    ChatID
	MessageID MessageID
	// ReplyMarkup is the new keyboard. Nil removes the keyboard.
	ReplyMarkup *InlineKeyboardMarkup
}

// EditMessageReplyMarkup changes only the keyboard of one of the bot's
// messages (G18), with or without attachments; the text stays and the message
// is not marked as edited. A nil ReplyMarkup removes the keyboard.
//
// 400 MESSAGE_NOT_CHANGED when the keyboard is the one it already has, or
// there is none to remove.
func (c *Client) EditMessageReplyMarkup(ctx context.Context, p EditMessageReplyMarkupParams) (*Message, error) {
	body := map[string]any{"chat_id": p.ChatID, "message_id": p.MessageID}
	return c.edit(ctx, "editMessageReplyMarkup", body, p.ReplyMarkup)
}

// edit validates the keyboard before any request and sends it only when there
// is one: its absence is what removes the keyboard.
func (c *Client) edit(ctx context.Context, method string, body map[string]any, markup *InlineKeyboardMarkup) (*Message, error) {
	if markup != nil {
		if err := markup.Validate(); err != nil {
			return nil, err
		}
		body["reply_markup"] = markup.toWire()
	}
	var raw wireMessage
	if err := c.call(ctx, method, body, nil, &raw); err != nil {
		return nil, err
	}
	return raw.toMessage(), nil
}

// MaxCallbackAnswerRunes is the server's ceiling for AnswerCallbackQuery's
// Text, in characters.
const MaxCallbackAnswerRunes = 200

// Codes answerCallbackQuery answers with. Neither is worth retrying.
const (
	// DescCallbackQueryNotFound: the id is unknown, another bot's, or older
	// than 15 minutes.
	DescCallbackQueryNotFound = "CALLBACK_QUERY_NOT_FOUND"
	// DescCallbackQueryAlreadyAnswered: the tap was already answered.
	DescCallbackQueryAlreadyAnswered = "CALLBACK_QUERY_ALREADY_ANSWERED"
)

// AnswerCallbackQueryParams answers a tap on a callback button.
type AnswerCallbackQueryParams struct {
	CallbackQueryID string
	// Text is shown only to the person who tapped, up to 200 characters.
	// Empty just ends the loading state.
	Text string
	// ShowAlert shows Text as a dialog with a button to close it, instead of a
	// brief notice.
	ShowAlert bool
}

// AnswerCallbackQuery answers a tap on a callback button (G18).
//
// A tap is answered once: a second answer is 400
// CALLBACK_QUERY_ALREADY_ANSWERED, and an unknown or expired id is 400
// CALLBACK_QUERY_NOT_FOUND.
func (c *Client) AnswerCallbackQuery(ctx context.Context, p AnswerCallbackQueryParams) error {
	if p.CallbackQueryID == "" {
		return &UsageError{Message: "answerCallbackQuery requires a CallbackQueryID"}
	}
	if n := utf8.RuneCountInString(p.Text); n > MaxCallbackAnswerRunes {
		return &UsageError{Message: fmt.Sprintf("%s: the answer is %d characters; the limit is %d", "TEXT_TOO_LONG", n, MaxCallbackAnswerRunes)}
	}
	body := map[string]any{"callback_query_id": p.CallbackQueryID}
	if p.Text != "" {
		body["text"] = p.Text
	}
	// Only when true: false is the server's default and a null is refused (M1).
	if p.ShowAlert {
		body["show_alert"] = true
	}
	var ok bool
	return c.call(ctx, "answerCallbackQuery", body, nil, &ok)
}

// MyCommandsParams is what GetMyCommands and DeleteMyCommands accept: both
// fields are reserved, default only.
type MyCommandsParams struct {
	// Scope is only {Type: "default"}, or nil.
	Scope *BotCommandScope
	// LanguageCode is only "".
	LanguageCode string
}

// SetMyCommandsParams replaces the bot's command menu.
type SetMyCommandsParams struct {
	// Commands is the whole menu, in the order people see it; it replaces the
	// one before. Nil or empty clears it, and goes out as [].
	Commands []BotCommand
	// Scope is only {Type: "default"}, or nil.
	Scope *BotCommandScope
	// LanguageCode is only "".
	LanguageCode string
}

// SetMyCommands replaces the bot's command menu (G19). The list is checked
// here first and refused, before any request, when the server would refuse it
// (a *UsageError starting with the server's code). An empty list clears the
// menu, like DeleteMyCommands.
//
// Sending the list the server already has changes nothing and spends no
// quota, so a bot can declare its menu on every start. A change has its own
// quota (six in a row, then one every ten seconds); a 429 is returned here and
// retried by Bot.SetMyCommands. The client itself never retries.
func (c *Client) SetMyCommands(ctx context.Context, p SetMyCommandsParams) error {
	if err := validateCommandContext(p.Scope, p.LanguageCode); err != nil {
		return err
	}
	if err := validateCommands(p.Commands); err != nil {
		return err
	}
	// Always present, also when empty: an absent list is a 400, only [] clears
	// it. A nil slice would marshal as null, so it is rebuilt.
	commands := make([]map[string]string, len(p.Commands))
	for i, cmd := range p.Commands {
		commands[i] = map[string]string{"command": cmd.Command, "description": cmd.Description}
	}
	body := commandContextBody(p.Scope, p.LanguageCode)
	body["commands"] = commands
	var ok bool
	return c.call(ctx, "setMyCommands", body, nil, &ok)
}

// GetMyCommands returns the bot's command menu in its declared order, or an
// empty list when it has none (G19).
func (c *Client) GetMyCommands(ctx context.Context, p MyCommandsParams) ([]BotCommand, error) {
	if err := validateCommandContext(p.Scope, p.LanguageCode); err != nil {
		return nil, err
	}
	var result json.RawMessage
	if err := c.call(ctx, "getMyCommands", commandContextBody(p.Scope, p.LanguageCode), nil, &result); err != nil {
		return nil, err
	}
	// A missing or malformed result is no menu, never a crash: decoded apart,
	// so a result of another shape is an empty list rather than an error.
	var raw []struct {
		Command     string `json:"command"`
		Description string `json:"description"`
	}
	if json.Unmarshal(result, &raw) != nil {
		raw = nil
	}
	commands := make([]BotCommand, len(raw))
	for i, r := range raw {
		commands[i] = BotCommand{Command: r.Command, Description: r.Description}
	}
	return commands, nil
}

// DeleteMyCommands clears the bot's command menu. Clearing a menu it does not
// have changes nothing (G19).
func (c *Client) DeleteMyCommands(ctx context.Context, p MyCommandsParams) error {
	if err := validateCommandContext(p.Scope, p.LanguageCode); err != nil {
		return err
	}
	var ok bool
	return c.call(ctx, "deleteMyCommands", commandContextBody(p.Scope, p.LanguageCode), nil, &ok)
}

// GetWebhookInfo reports the bot's webhook state. An empty State means it is
// still polling.
func (c *Client) GetWebhookInfo(ctx context.Context) (WebhookInfo, error) {
	var raw wireWebhookInfo
	if err := c.call(ctx, "getWebhookInfo", struct{}{}, nil, &raw); err != nil {
		return WebhookInfo{}, err
	}
	info := WebhookInfo{
		URL:                 raw.URL,
		HasSecretToken:      raw.HasSecretToken,
		PendingUpdateCount:  raw.PendingUpdateCount,
		LastErrorMessage:    raw.LastErrorMessage,
		State:               raw.State,
		DeveloperKeyPreview: raw.DeveloperKeyPreview,
	}
	if raw.LastErrorDate > 0 {
		info.LastErrorAt = time.Unix(raw.LastErrorDate, 0).UTC()
	}
	return info, nil
}

func (c *Client) SendChatAction(ctx context.Context, chatID ChatID, action ChatAction) error {
	var ok bool
	return c.call(ctx, "sendChatAction", map[string]any{"chat_id": chatID, "action": action}, nil, &ok)
}

// Download streams an attachment's bytes from its URL (G14). The caller must
// close the reader.
//
// The URL is fetched exactly as received: it may carry a signature that
// rebuilding it would break. It points at the media store, not at the Bot API,
// so the request carries no token. Nothing is buffered, and ctx bounds the
// whole transfer: the client's overall timeout does not apply to it.
func (c *Client) Download(ctx context.Context, a Attachment) (io.ReadCloser, error) {
	where := withoutQuery(a.URL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return nil, &TransportError{Method: "download", cause: hideURL(err, a.URL, where, c.token)}
	}
	resp, err := c.transfer.Do(req)
	if err != nil {
		return nil, &TransportError{Method: "download", cause: hideURL(err, a.URL, where, c.token)}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_ = resp.Body.Close()
		return nil, &DownloadError{Status: resp.StatusCode, URL: where}
	}
	return resp.Body, nil
}

// withoutQuery drops the query and fragment, which may hold a signature that
// grants access to the file.
func withoutQuery(raw string) string {
	if cut := strings.IndexAny(raw, "?#"); cut >= 0 {
		return raw[:cut]
	}
	return raw
}

// hideURL keeps a signed URL's query out of an error message, like the token.
func hideURL(err error, full, shown, token string) error {
	return &redactedError{msg: redactText(strings.ReplaceAll(err.Error(), full, shown), token), cause: err}
}

func (c *Client) clampLimit(limit int) (int, error) {
	if limit == 0 {
		return MaxLimit, nil
	}
	if limit < 1 {
		// The server answers 400 to these. Rejecting locally, with the reason,
		// beats spending a request to be told the same thing less clearly.
		return 0, &UsageError{Message: fmt.Sprintf("limit must be at least 1, got %d", limit)}
	}
	if limit > MaxLimit {
		c.warn(fmt.Sprintf("limit %d clamped to the server maximum of %d", limit, MaxLimit))
		return MaxLimit, nil
	}
	return limit, nil
}

func (c *Client) clampHistoryLimit(limit int) (int, error) {
	if limit < 1 {
		return 0, &UsageError{Message: fmt.Sprintf("limit must be an integer of at least 1, got %d", limit)}
	}
	if limit > MaxHistoryLimit {
		c.warn(fmt.Sprintf("history limit %d clamped to the server maximum of %d", limit, MaxHistoryLimit))
		return MaxHistoryLimit, nil
	}
	return limit, nil
}

func (c *Client) clampTimeout(seconds int) (int, error) {
	if seconds < 0 {
		return 0, &UsageError{Message: fmt.Sprintf("timeoutSeconds must not be negative, got %d", seconds)}
	}
	if seconds > MaxTimeoutSeconds {
		c.warn(fmt.Sprintf("timeoutSeconds %d clamped to the server maximum of %d", seconds, MaxTimeoutSeconds))
		return MaxTimeoutSeconds, nil
	}
	return seconds, nil
}

func (c *Client) call(ctx context.Context, method string, body any, headers map[string]string, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return &UsageError{Message: fmt.Sprintf("%s: could not encode the request: %s", method, err)}
	}
	return c.send(ctx, c.http, method, bytes.NewReader(payload), int64(len(payload)), "application/json", headers, out)
}

// send posts a prepared body and reads the envelope. length is the exact body
// size, sent as Content-Length.
func (c *Client) send(ctx context.Context, client *http.Client, method string, body io.Reader, length int64,
	contentType string, headers map[string]string, out any) error {
	endpoint := c.baseURL + "/" + tokenSegment(c.token) + "/" + method

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return &TransportError{Method: method, cause: redactError(err, c.token)}
	}
	req.ContentLength = length
	req.Header.Set("Content-Type", contentType)
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		// The URL is in here. Redact before it can reach a log.
		return &TransportError{Method: method, cause: redactError(err, c.token)}
	}
	defer resp.Body.Close()

	var envelope struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter float64 `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return &TransportError{
			Method: method,
			cause:  redactError(fmt.Errorf("body was not JSON (HTTP %d): %w", resp.StatusCode, err), c.token),
		}
	}
	if !envelope.OK {
		code := envelope.ErrorCode
		if code == 0 {
			code = resp.StatusCode
		}
		description := envelope.Description
		if description == "" {
			description = "UNKNOWN"
		}
		apiErr := &APIError{Code: code, Description: description, Method: method}
		if envelope.Parameters.RetryAfter > 0 {
			apiErr.RetryAfter = time.Duration(envelope.Parameters.RetryAfter * float64(time.Second))
		}
		return apiErr
	}
	if out == nil || len(envelope.Result) == 0 {
		return nil
	}
	if err := json.Unmarshal(envelope.Result, out); err != nil {
		return &TransportError{
			Method: method,
			cause:  redactError(fmt.Errorf("result did not match the expected shape: %w", err), c.token),
		}
	}
	return nil
}

// isInsecure reports plaintext to a non-loopback host. Loopback only, and
// deliberately not *.local: mDNS can resolve to a real machine on the network.
func isInsecure(baseURL string) bool {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "http" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "::1" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return false
	}
	return true
}
