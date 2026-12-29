package chaskybot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

// Event is one update delivered to a handler, with the shortcuts for answering
// it. Named Event rather than Context so it never reads as a context.Context.
type Event struct {
	Update  Update
	Message *Message
	ChatID  ChatID

	client   *Client
	attempts int
	onError  func(error)
}

// ReplyOptions are the optional parts of a reply.
type ReplyOptions struct {
	ReplyToMessageID MessageID
	// Mentions maps the name as it appears in the text to a user id (G12).
	Mentions map[string]UserID
	// ReplyMarkup is the buttons under the reply, built with InlineKeyboard
	// (G18).
	ReplyMarkup *InlineKeyboardMarkup
	// OriginUpdateID is the update this reply answers, for an organization
	// bot. It is never filled in from the event: zero leaves it out.
	OriginUpdateID UpdateID
	// InboxID is the inbox of an inbox:conv: chat. Left empty, the reply uses
	// the incoming message's own (see inboxFor).
	InboxID string
	// Lang is "es" or "en", the language of the footer the server appends to
	// a reply to an external customer. Sent only when set.
	Lang string
}

// inboxFor is the inbox id a shortcut sends: the caller's, else, in an
// inbox:conv: chat, the one of the message being answered, which is the inbox
// the server requires there. It is read from the message's own fields
// (surface, type and inbox_id) and never from the chat id, which stays
// opaque (G9). Anywhere else nothing is added: the server ignores it.
func (e *Event) inboxFor(explicit string) string {
	if explicit != "" || e.Message == nil {
		return explicit
	}
	if c := e.Message.Chat; c.Surface == "inbox" && c.Type == "conversation" {
		return e.Message.InboxID
	}
	return ""
}

// Reply sends to this update's chat with a managed Idempotency-Key.
func (e *Event) Reply(ctx context.Context, text string) (*Message, error) {
	return e.ReplyWith(ctx, text, ReplyOptions{})
}

// ReplyWith is Reply plus options. Retries reuse the same key, mentions included.
func (e *Event) ReplyWith(ctx context.Context, text string, o ReplyOptions) (*Message, error) {
	return sendWithRetry(ctx, e.client, SendMessageParams{
		ReplyToMessageID: o.ReplyToMessageID,
		Mentions:         o.Mentions,
		ReplyMarkup:      o.ReplyMarkup,
		OriginUpdateID:   o.OriginUpdateID,
		InboxID:          e.inboxFor(o.InboxID),
		Lang:             o.Lang,
		// G9: the chat id goes back exactly as it arrived. Never parsed, never
		// rebuilt — a real chat id carries "bot:" twice, and anything that
		// takes it apart breaks against a live server.
		ChatID: e.ChatID,
		Text:   text,
	}, e.attempts, e.onError)
}

// NoteOptions are the optional parts of a note.
type NoteOptions struct {
	// InboxID is as in ReplyOptions.
	InboxID string
	// SuggestedReply marks the note as a draft reply a member can send to the
	// customer.
	SuggestedReply bool
	// OriginUpdateID is as in ReplyOptions.
	OriginUpdateID UpdateID
}

// Note leaves an internal note in this update's chat (inbox or Maildesk). It
// is sent once: the server has no Idempotency-Key for notes, so a resend after
// a failure that may have reached it would leave the note twice. A transient
// failure is returned, and the author decides.
func (e *Event) Note(ctx context.Context, text string, o NoteOptions) (*Note, error) {
	return e.client.SendNote(ctx, SendNoteParams{
		ChatID:         e.ChatID,
		Text:           text,
		InboxID:        e.inboxFor(o.InboxID),
		SuggestedReply: o.SuggestedReply,
		OriginUpdateID: o.OriginUpdateID,
	})
}

// DocumentOptions are the optional parts of a document reply.
type DocumentOptions struct {
	// Caption is up to 1024 characters; Mentions name people as they appear
	// in it.
	Caption          string
	ReplyToMessageID MessageID
	Mentions         map[string]UserID
	// ReplyMarkup is the buttons under the document (G18).
	ReplyMarkup *InlineKeyboardMarkup
	// OriginUpdateID is as in ReplyOptions.
	OriginUpdateID UpdateID
}

// ReplyDocument sends a file to this update's chat with a managed
// Idempotency-Key. A transient failure resends the whole file, opened again,
// under the same key; a 413 is not resent (G15).
func (e *Event) ReplyDocument(ctx context.Context, file InputFile, o DocumentOptions) (*Message, error) {
	return withRetry(ctx, func(key string) (*Message, error) {
		return e.client.SendDocument(ctx, SendDocumentParams{
			ChatID:           e.ChatID,
			Document:         file,
			Caption:          o.Caption,
			ReplyToMessageID: o.ReplyToMessageID,
			Mentions:         o.Mentions,
			ReplyMarkup:      o.ReplyMarkup,
			OriginUpdateID:   o.OriginUpdateID,
			IdempotencyKey:   key,
		})
	}, e.attempts, e.onError)
}

// CreateAudioList creates an audio list for whoever wrote this update's
// message, with this bot authorized to add to it. The server answers the same
// list for the same message, so the transient is retried.
func (e *Event) CreateAudioList(ctx context.Context, name string) (*AudioList, error) {
	return retry(ctx, func() (*AudioList, error) {
		return e.client.CreateAudioList(ctx, CreateAudioListParams{MessageID: e.Message.ID, Name: name})
	}, e.attempts, e.onError)
}

// AddAudioToList is the client's AddAudioToList with a managed
// Idempotency-Key: a transient failure resends the whole file under the same
// key. Any IdempotencyKey in p is replaced.
func (b *Bot) AddAudioToList(ctx context.Context, p AddAudioToListParams) (*Audio, error) {
	return addAudioWithRetry(ctx, b.client, p, b.attempts, b.emitError)
}

// AddAudioToList is Bot.AddAudioToList from inside a handler.
func (e *Event) AddAudioToList(ctx context.Context, p AddAudioToListParams) (*Audio, error) {
	return addAudioWithRetry(ctx, e.client, p, e.attempts, e.onError)
}

// Typing is explicit on purpose: the runtime never sends a chat action by
// itself. Whether the indicator helps depends on how long the bot takes, which
// is the author's call, not the SDK's.
func (e *Event) Typing(ctx context.Context) error {
	return e.client.SendChatAction(ctx, e.ChatID, ActionTyping)
}

// React sets the bot's reaction on this update's message: an emoji, a
// canonical key, or "" to remove it. A transient failure is retried; the call
// is idempotent, so no Idempotency-Key is involved (G17).
func (e *Event) React(ctx context.Context, reaction string) error {
	_, err := retry(ctx, func() (struct{}, error) {
		return struct{}{}, e.client.SetMessageReaction(ctx, e.ChatID, e.Message.ID, reaction)
	}, e.attempts, e.onError)
	return err
}

// History walks this chat's history page by page, newest first (G16). Limit
// zero leaves the page size to the server.
func (e *Event) History(limit int) *HistoryPager {
	return e.client.ChatHistoryPages(ChatHistoryParams{ChatID: e.ChatID, Limit: limit})
}

type Handler func(ctx context.Context, e *Event) error

// CallbackEvent is a tap on one of the bot's callback buttons (G18).
type CallbackEvent struct {
	Update Update
	Query  *CallbackQuery

	client   *Client
	attempts int
	onError  func(error)
}

// AnswerOptions are the optional parts of an answer to a tap.
type AnswerOptions struct {
	// Text is shown only to the person who tapped, up to 200 characters.
	Text string
	// ShowAlert shows Text as a dialog instead of a brief notice.
	ShowAlert bool
}

// Answer calls AnswerCallbackQuery for this tap. Call it once: a second answer
// is 400 CALLBACK_QUERY_ALREADY_ANSWERED, returned and never retried. A
// transient failure (a 429, a 5xx, the network) is retried. The runtime never
// answers on its own: a tap left unanswered ends its loading state after 15
// seconds.
func (e *CallbackEvent) Answer(ctx context.Context, o AnswerOptions) error {
	_, err := retry(ctx, func() (struct{}, error) {
		return struct{}{}, e.client.AnswerCallbackQuery(ctx, AnswerCallbackQueryParams{
			CallbackQueryID: e.Query.ID,
			Text:            o.Text,
			ShowAlert:       o.ShowAlert,
		})
	}, e.attempts, e.onError)
	return err
}

// EditText calls EditMessageText on the tapped message. A nil markup removes
// the keyboard, as in Telegram. A transient failure is retried; 400
// MESSAGE_NOT_CHANGED is returned and never retried. A tap that carried no
// message returns a UsageError.
func (e *CallbackEvent) EditText(ctx context.Context, text string, markup *InlineKeyboardMarkup) (*Message, error) {
	m, err := e.tappedMessage("EditText")
	if err != nil {
		return nil, err
	}
	return retry(ctx, func() (*Message, error) {
		return e.client.EditMessageText(ctx, EditMessageTextParams{ChatID: m.Chat.ID, MessageID: m.ID, Text: text, ReplyMarkup: markup})
	}, e.attempts, e.onError)
}

// EditReplyMarkup calls EditMessageReplyMarkup on the tapped message: only
// the buttons change. A nil markup removes the keyboard. Retried and returned
// like EditText.
func (e *CallbackEvent) EditReplyMarkup(ctx context.Context, markup *InlineKeyboardMarkup) (*Message, error) {
	m, err := e.tappedMessage("EditReplyMarkup")
	if err != nil {
		return nil, err
	}
	return retry(ctx, func() (*Message, error) {
		return e.client.EditMessageReplyMarkup(ctx, EditMessageReplyMarkupParams{ChatID: m.Chat.ID, MessageID: m.ID, ReplyMarkup: markup})
	}, e.attempts, e.onError)
}

func (e *CallbackEvent) tappedMessage(shortcut string) (*Message, error) {
	if e.Query.Message == nil {
		return nil, &UsageError{Message: shortcut + ": the tap carried no message to edit; use the client with its chat and message ids"}
	}
	return e.Query.Message, nil
}

// Client is the raw client, to send or edit beyond the answer.
func (e *CallbackEvent) Client() *Client { return e.client }

type CallbackHandler func(ctx context.Context, e *CallbackEvent) error

type BotOptions struct {
	Options
	Transport Transport
	// SendAttempts bounds the retries of one logical send. All of them reuse
	// the same Idempotency-Key.
	SendAttempts int
}

type Bot struct {
	client    *Client
	transport Transport
	attempts  int

	mu             sync.Mutex
	running        bool
	commands       map[string]Handler
	handlers       []Handler
	attachments    []Handler
	callbacks      []CallbackHandler
	updateHandlers []func(ctx context.Context, u *Update) error
	onErrors       []func(error)
	// username is learned from getMe the first time a suffixed command needs
	// it (G13).
	username string
}

func New(opts BotOptions) (*Bot, error) {
	client, err := NewClient(opts.Options)
	if err != nil {
		return nil, err
	}
	transport := opts.Transport
	if transport == nil {
		transport = Polling(PollingOptions{})
	}
	attempts := opts.SendAttempts
	if attempts <= 0 {
		attempts = 4
	}
	return &Bot{client: client, transport: transport, attempts: attempts, commands: map[string]Handler{}}, nil
}

func (b *Bot) Client() *Client { return b.client }

func (b *Bot) Command(name string, h Handler) *Bot {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.commands[strings.TrimPrefix(name, "/")] = h
	return b
}

// Handle registers a handler for any text message that matched no command.
func (b *Bot) Handle(h Handler) *Bot {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handlers = append(b.handlers, h)
	return b
}

// HandleAttachment registers a handler for a message that carries
// attachments. It runs instead of the command and text handlers: such a
// message has an empty Text, and what was written is Caption (G14).
func (b *Bot) HandleAttachment(h Handler) *Bot {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.attachments = append(b.attachments, h)
	return b
}

// HandleCallbackQuery registers a handler for a tap on a callback button. The
// update carries no Message, so the command and text handlers never see it
// (G18).
func (b *Bot) HandleCallbackQuery(h CallbackHandler) *Bot {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.callbacks = append(b.callbacks, h)
	return b
}

// HandleUpdate registers a hook that runs for EVERY update, before command and
// text dispatch, including kinds this version has no type for (G10). It is the
// place to read Update.MyChatMember or Update.Raw.
func (b *Bot) HandleUpdate(h func(ctx context.Context, u *Update) error) *Bot {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.updateHandlers = append(b.updateHandlers, h)
	return b
}

// SetMyCommands replaces the bot's command menu with the client's
// SetMyCommands, retrying the transient (a 429 waits retry_after, a 5xx, the
// network). The list replaces the whole menu and an identical list changes
// nothing, so resending it is always safe. A 400 is returned at once (G19).
func (b *Bot) SetMyCommands(ctx context.Context, p SetMyCommandsParams) error {
	_, err := retry(ctx, func() (struct{}, error) {
		return struct{}{}, b.client.SetMyCommands(ctx, p)
	}, b.attempts, b.emitError)
	return err
}

// GetMyCommands reads the menu as the server has it, in order. Retried like
// SetMyCommands (G19).
func (b *Bot) GetMyCommands(ctx context.Context, p MyCommandsParams) ([]BotCommand, error) {
	return retry(ctx, func() ([]BotCommand, error) {
		return b.client.GetMyCommands(ctx, p)
	}, b.attempts, b.emitError)
}

// DeleteMyCommands clears the menu. Retried like SetMyCommands (G19).
func (b *Bot) DeleteMyCommands(ctx context.Context, p MyCommandsParams) error {
	_, err := retry(ctx, func() (struct{}, error) {
		return struct{}{}, b.client.DeleteMyCommands(ctx, p)
	}, b.attempts, b.emitError)
	return err
}

// FindChats looks a customer up by email or phone with the client's
// FindChats, retrying the transient. It only reads, so a resend is safe; a 429
// SMITH_FIND_CHATS_RATE_LIMITED waits its retry_after.
func (b *Bot) FindChats(ctx context.Context, p FindChatsParams) ([]Chat, error) {
	return retry(ctx, func() ([]Chat, error) {
		return b.client.FindChats(ctx, p)
	}, b.attempts, b.emitError)
}

func (b *Bot) OnError(fn func(error)) *Bot {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onErrors = append(b.onErrors, fn)
	return b
}

// ErrAlreadyRunning guards G1: exactly one in-flight poll per instance. Two
// overlapping polls on one bot used to split the updates silently; the server
// now answers 409, but the SDK should never be the one causing it.
var ErrAlreadyRunning = errors.New("chaskybot: this bot is already running")

// Run blocks until ctx is cancelled, which returns nil, or until a terminal
// failure such as 401, 403 or 409 CONFLICT_POLLING, which is returned.
func (b *Bot) Run(ctx context.Context) error {
	b.mu.Lock()
	if b.running {
		b.mu.Unlock()
		return ErrAlreadyRunning
	}
	b.running = true
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.running = false
		b.mu.Unlock()
	}()

	return b.transport.Run(ctx, TransportDeps{
		Client:   b.client,
		OnUpdate: b.dispatch,
		OnError:  b.emitError,
	})
}

func (b *Bot) emitError(err error) {
	b.mu.Lock()
	listeners := append([]func(error){}, b.onErrors...)
	b.mu.Unlock()
	for _, fn := range listeners {
		fn(err)
	}
}

func (b *Bot) dispatch(ctx context.Context, update Update) error {
	b.mu.Lock()
	hooks := append([]func(context.Context, *Update) error{}, b.updateHandlers...)
	b.mu.Unlock()
	for _, hook := range hooks {
		if err := hook(ctx, &update); err != nil {
			return err
		}
	}
	if update.CallbackQuery != nil {
		return b.dispatchCallback(ctx, update)
	}
	if update.Message == nil {
		return nil
	}
	event := &Event{
		Update:   update,
		Message:  update.Message,
		ChatID:   update.Message.Chat.ID,
		client:   b.client,
		attempts: b.attempts,
		onError:  b.emitError,
	}

	if len(update.Message.Attachments) > 0 {
		// Never the text handler: it would see "" and answer a file as if it
		// were an empty message (G14).
		b.mu.Lock()
		handlers := append([]Handler{}, b.attachments...)
		b.mu.Unlock()
		for _, fn := range handlers {
			if err := fn(ctx, event); err != nil {
				return err
			}
		}
		return nil
	}

	handler, err := b.commandHandler(ctx, update.Message.Text)
	if err != nil {
		return err
	}
	if handler != nil {
		return handler(ctx, event)
	}
	b.mu.Lock()
	fallbacks := append([]Handler{}, b.handlers...)
	b.mu.Unlock()

	for _, fn := range fallbacks {
		if err := fn(ctx, event); err != nil {
			return err
		}
	}
	return nil
}

func (b *Bot) dispatchCallback(ctx context.Context, update Update) error {
	b.mu.Lock()
	handlers := append([]CallbackHandler{}, b.callbacks...)
	b.mu.Unlock()
	event := &CallbackEvent{
		Update:   update,
		Query:    update.CallbackQuery,
		client:   b.client,
		attempts: b.attempts,
		onError:  b.emitError,
	}
	for _, fn := range handlers {
		if err := fn(ctx, event); err != nil {
			return err
		}
	}
	return nil
}

// commandHandler returns the handler for a command addressed to this bot, or
// nil when the text is not one (G13).
func (b *Bot) commandHandler(ctx context.Context, text string) (Handler, error) {
	name, target, hasTarget := parseCommand(text)
	if name == "" {
		return nil, nil
	}
	b.mu.Lock()
	handler := b.commands[name]
	username := b.username
	b.mu.Unlock()
	if handler == nil || !hasTarget {
		return handler, nil
	}
	if username == "" {
		// Asked once, and only when a suffix makes it matter. A failure is not
		// cached: it surfaces like any handler failure and the next suffixed
		// command asks again.
		me, err := b.client.GetMe(ctx)
		if err != nil {
			return nil, err
		}
		username = me.Username
		b.mu.Lock()
		b.username = username
		b.mu.Unlock()
	}
	if !sameUsername(target, username) {
		return nil, nil
	}
	return handler, nil
}

// sendWithRetry implements G4: one key per logical message, the SAME key on
// every retry of THAT message.
//
// The key is generated once, outside the loop. A fresh key per attempt turns a
// retry into a second message and the user sees the bot answer twice; reusing
// one key across different messages makes the server discard the second
// SILENTLY, which is worse because it looks like it worked.
func sendWithRetry(ctx context.Context, c *Client, p SendMessageParams, attempts int, onError func(error)) (*Message, error) {
	return withRetry(ctx, func(key string) (*Message, error) {
		p.IdempotencyKey = key
		return c.SendMessage(ctx, p)
	}, attempts, onError)
}

// withRetry runs one logical send: one key, the same on every attempt.
func withRetry[T any](ctx context.Context, send func(key string) (T, error), attempts int, onError func(error)) (T, error) {
	key, err := newIdempotencyKey()
	if err != nil {
		var zero T
		return zero, err
	}
	return retry(ctx, func() (T, error) { return send(key) }, attempts, onError)
}

func addAudioWithRetry(ctx context.Context, c *Client, p AddAudioToListParams, attempts int, onError func(error)) (*Audio, error) {
	return withRetry(ctx, func(key string) (*Audio, error) {
		p.IdempotencyKey = key
		return c.AddAudioToList(ctx, p)
	}, attempts, onError)
}

// retry retries the transient (G7, G11); anything else is returned at once.
func retry[T any](ctx context.Context, call func() (T, error), attempts int, onError func(error)) (T, error) {
	var zero T
	var last error
	for attempt := 1; attempt <= attempts; attempt++ {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		result, err := call()
		if err == nil {
			return result, nil
		}
		last = err
		if classify(err, sourceCall) != classTransient {
			return zero, err
		}
		if attempt == attempts {
			break
		}
		if onError != nil {
			onError(err)
		}
		if !sleepCtx(ctx, retryDelay(err, backoff(attempt, 250*time.Millisecond, 4*time.Second))) {
			return zero, ctx.Err()
		}
	}
	return zero, last
}

func newIdempotencyKey() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// Without randomness a unique key cannot be produced, and reusing one
		// makes the server drop the message without saying so. Not sending is
		// the safer failure: it is visible.
		return "", &UsageError{Message: "no secure randomness available to build an Idempotency-Key; refusing to send"}
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	s := hex.EncodeToString(b[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:], nil
}

// parseCommand splits "/name@target args" by the server's rule (isCommandFor):
// the command word runs from the slash to the first whitespace, with no
// trimming before the slash. hasTarget reports an "@"; a bare "/name@" has an
// empty target, which addresses no bot. An empty name means the text is not a
// command at all.
func parseCommand(text string) (name, target string, hasTarget bool) {
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	word := text[1:]
	if end := strings.IndexAny(word, " \t\r\n"); end >= 0 {
		word = word[:end]
	}
	return strings.Cut(word, "@")
}

// sameUsername compares case-insensitively, with a leading "@" ignored on the
// bot's side.
func sameUsername(target, username string) bool {
	return target != "" && strings.EqualFold(target, strings.TrimPrefix(username, "@"))
}
