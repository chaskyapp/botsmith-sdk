package conformance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	chaskybot "github.com/chaskyapp/botsmith-sdk/go"
)

// NewSDKBot binds chaskybot to the runner.
type sdkBot struct {
	bot    *chaskybot.Bot
	cancel context.CancelFunc
	done   chan struct{}

	mu            sync.Mutex
	stoppedItself bool
	runs          map[int64]int
	errs          []ReportedError
	warns         []string
	seen          []any
	history       []any
	messages      []any
	callbacks     []any
	commands      []any
	calls         []any
	scratch       string
}

func NewSDKBot(opts BotOptions) BotUnderTest {
	s := &sdkBot{runs: map[int64]int{}, done: make(chan struct{})}

	bot, err := chaskybot.New(chaskybot.BotOptions{
		Options: chaskybot.Options{
			Token:     opts.Token,
			BaseURL:   opts.BaseURL,
			OnWarning: s.recordWarning,
		},
		Transport: chaskybot.Polling(chaskybot.PollingOptions{
			Limit:          opts.Limit,
			TimeoutSeconds: opts.TimeoutSeconds,
			// Short so a case exercising a retry finishes inside its timeout.
			RetryBase:   20 * time.Millisecond,
			RetryMax:    200 * time.Millisecond,
			PausedRetry: 20 * time.Millisecond,
		}),
	})
	if err != nil {
		panic(fmt.Sprintf("conformance: could not build the bot: %s", err))
	}

	spec := opts.Handler
	var document, audio chaskybot.InputFile
	if d := spec.ReplyDocument; d != nil {
		document = s.sparseFile(d.FileName, d.Bytes)
	}
	if a := spec.AudioList; a != nil {
		audio = s.sparseFile(a.FileName, a.Bytes)
	}
	// Counted in the catch-all hook, so an update kind the SDK has no type for
	// is counted too (G10).
	bot.HandleUpdate(func(ctx context.Context, u *chaskybot.Update) error {
		s.mu.Lock()
		s.runs[u.ID]++
		s.mu.Unlock()
		return nil
	})
	bot.Handle(func(ctx context.Context, e *chaskybot.Event) error {
		id := e.Update.ID

		for _, thrown := range spec.ThrowOnUpdateIds {
			if thrown == id {
				return fmt.Errorf("handler failed on update %d", id)
			}
		}
		if spec.RecordMessages {
			s.recordMessage(id, e.Message)
		}
		if h := spec.ReadHistory; h != nil {
			messageIds := []string{}
			pager := e.History(h.Limit)
			for pager.Next(ctx) {
				for _, m := range pager.Page().Messages {
					messageIds = append(messageIds, m.ID)
				}
			}
			if err := pager.Err(); err != nil {
				return err
			}
			s.mu.Lock()
			s.history = append(s.history, map[string]any{"updateId": id, "messageIds": messageIds})
			s.mu.Unlock()
		}
		if spec.React != nil {
			if err := e.React(ctx, *spec.React); err != nil {
				return err
			}
		}
		for _, call := range spec.MyCommands {
			// Each call on its own: a refused one is reported and the next
			// still runs.
			if err := s.callMyCommands(ctx, bot, call); err != nil {
				s.recordError(err)
			}
		}
		for _, call := range spec.Calls {
			// As with myCommands: a refused call is reported, the next runs.
			if err := s.callBot(ctx, bot, e, call); err != nil {
				s.recordError(err)
			}
		}
		if a := spec.AudioList; a != nil {
			list, err := e.CreateAudioList(ctx, a.Name)
			if err != nil {
				return err
			}
			if _, err := e.AddAudioToList(ctx, chaskybot.AddAudioToListParams{
				ListID: list.ListID, Title: a.Title, Audio: audio,
				Duration: time.Duration(a.DurationSeconds) * time.Second,
			}); err != nil {
				return err
			}
		}
		if spec.Kind == "noop" {
			return nil
		}
		if d := spec.ReplyDocument; d != nil {
			_, err := e.ReplyDocument(ctx, document, chaskybot.DocumentOptions{Caption: d.Caption, OriginUpdateID: spec.OriginUpdateID})
			return err
		}
		text := spec.ReplyText
		if text == "" {
			text = e.Message.Text
		}
		opts := chaskybot.ReplyOptions{OriginUpdateID: spec.OriginUpdateID, InboxID: spec.ReplyInboxID, Lang: spec.ReplyLang}
		if spec.MentionBack {
			// Nil when the message mentioned no one: the field must not be sent.
			for _, m := range e.Message.Mentions {
				if opts.Mentions == nil {
					opts.Mentions = map[string]string{}
				}
				opts.Mentions[m.Name] = m.UserID
			}
		}
		if len(spec.ReplyKeyboard) > 0 {
			// A keyboard the server would refuse fails here, before any
			// request (G18).
			opts.ReplyMarkup = buildKeyboard(spec.ReplyKeyboard)
		}
		_, err := e.ReplyWith(ctx, text, opts)
		return err
	})
	if spec.RecordCallbacks || spec.AnswerCallback != nil || spec.EditCallback != nil {
		bot.HandleCallbackQuery(func(ctx context.Context, e *chaskybot.CallbackEvent) error {
			if spec.RecordCallbacks {
				q := e.Query
				var message any
				if m := q.Message; m != nil {
					message = map[string]any{
						"message_id":   m.ID,
						"chat_id":      m.Chat.ID,
						"text":         m.Text,
						"reply_markup": wireKeyboard(m.ReplyMarkup),
					}
				}
				isBot := q.From.IsBot != nil && *q.From.IsBot
				from := map[string]any{"id": q.From.ID, "name": q.From.Name, "is_bot": isBot}
				if q.From.Username != nil {
					from["username"] = *q.From.Username
				}
				s.mu.Lock()
				s.callbacks = append(s.callbacks, map[string]any{
					"updateId": e.Update.ID,
					"id":       q.ID,
					"data":     q.Data,
					"from":     from,
					"message":  message,
				})
				s.mu.Unlock()
			}
			if a := spec.AnswerCallback; a != nil {
				if err := e.Answer(ctx, chaskybot.AnswerOptions{Text: a.Text, ShowAlert: a.ShowAlert}); err != nil {
					return err
				}
			}
			if edit := spec.EditCallback; edit != nil {
				var markup *chaskybot.InlineKeyboardMarkup
				if len(edit.Keyboard) > 0 {
					markup = buildKeyboard(edit.Keyboard)
				}
				var err error
				if edit.Text != nil {
					_, err = e.EditText(ctx, *edit.Text, markup)
				} else {
					_, err = e.EditReplyMarkup(ctx, markup)
				}
				return err
			}
			return nil
		})
	}
	if spec.RecordAttachments {
		bot.HandleAttachment(func(ctx context.Context, e *chaskybot.Event) error {
			attachments := []any{}
			for _, a := range e.Message.Attachments {
				wire := wireAttachment(a)
				if spec.DownloadAttachments {
					n, err := countBytes(ctx, bot.Client(), a)
					if err != nil {
						return err
					}
					wire["downloadedBytes"] = n
				}
				attachments = append(attachments, wire)
			}
			// Back into wire names, so the case compares one shape across
			// languages (SCHEMA.md, attachmentsSeen).
			s.mu.Lock()
			s.seen = append(s.seen, map[string]any{
				"updateId":             e.Update.ID,
				"text":                 e.Message.Text,
				"caption":              e.Message.Caption,
				"attachmentsTruncated": e.Message.AttachmentsTruncated,
				"attachments":          attachments,
			})
			s.mu.Unlock()
			return nil
		})
	}
	for name, text := range spec.Commands {
		text := text
		bot.Command(name, func(ctx context.Context, e *chaskybot.Event) error {
			_, err := e.Reply(ctx, text)
			return err
		})
	}
	bot.OnError(s.recordError)

	s.bot = bot
	return s
}

// sparseFile is a file of that size in the run's scratch directory. Sparse:
// the size is what a case is about, and a file of holes costs no disk and no
// time to create.
func (s *sdkBot) sparseFile(name string, size int64) chaskybot.InputFile {
	if s.scratch == "" {
		dir, err := os.MkdirTemp("", "botsmith-conformance-")
		if err != nil {
			panic(fmt.Sprintf("conformance: %s", err))
		}
		s.scratch = dir
	}
	path := filepath.Join(s.scratch, name)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		panic(fmt.Sprintf("conformance: %s", err))
	}
	if err := os.Truncate(path, size); err != nil {
		panic(fmt.Sprintf("conformance: %s", err))
	}
	file, err := chaskybot.FileFromPath(path)
	if err != nil {
		panic(fmt.Sprintf("conformance: %s", err))
	}
	return file
}

func (s *sdkBot) Start(ctx context.Context) {
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	go func() {
		defer close(s.done)
		// Run returns the terminal error; cancellation returns nil. That is why
		// this SDK has no OnFatal: in Go, an error that ends the loop belongs in
		// the return value.
		if err := s.bot.Run(runCtx); err != nil && !errors.Is(err, context.Canceled) {
			s.mu.Lock()
			s.stoppedItself = true
			s.mu.Unlock()
			// A terminal failure is also an error the caller sees: cases assert
			// on it by position in Errors(), so hiding it would make those
			// assertions untestable.
			s.recordError(err)
		}
	}()
}

// StartAgain runs the bot with an already-cancelled context.
//
// If the bot is running, Run rejects before it ever looks at the context, which
// is the answer this asks for. If it is not, the cancelled context makes Run
// return immediately instead of blocking the suite — so the call is safe either
// way and the two outcomes stay distinguishable.
func (s *sdkBot) StartAgain() error {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return s.bot.Run(ctx)
}

func (s *sdkBot) Stop() {
	if s.scratch != "" {
		defer os.RemoveAll(s.scratch)
	}
	if s.cancel != nil {
		s.cancel()
	}
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
		// Never block the whole suite on one bot that will not stop; the case
		// fails on its assertions instead.
	}
}

func (s *sdkBot) StoppedItself() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stoppedItself
}

func (s *sdkBot) HandlerRuns() map[int64]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int64]int{}
	for k, v := range s.runs {
		out[k] = v
	}
	return out
}

func (s *sdkBot) Errors() []ReportedError {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ReportedError{}, s.errs...)
}

func (s *sdkBot) Warnings() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.warns...)
}

func (s *sdkBot) AttachmentsSeen() []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]any{}, s.seen...)
}

func (s *sdkBot) MessagesSeen() []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]any{}, s.messages...)
}

// recordMessage translates what the handler received back into wire names, so
// the case compares one shape across languages (SCHEMA.md, messagesSeen). An
// optional field is in the record only when the SDK exposes it.
func (s *sdkBot) recordMessage(updateID int64, m *chaskybot.Message) {
	chat := map[string]any{"id": m.Chat.ID, "type": m.Chat.Type}
	if m.Chat.Title != "" {
		chat["title"] = m.Chat.Title
	}
	if m.Chat.Surface != "" {
		chat["surface"] = m.Chat.Surface
	}
	from := map[string]any{"id": m.From.ID, "name": m.From.Name}
	if m.From.IsBot != nil {
		from["is_bot"] = *m.From.IsBot
	}
	if m.From.Username != nil {
		from["username"] = *m.From.Username
	}
	if m.From.Email != nil {
		from["email"] = *m.From.Email
	}
	record := map[string]any{"updateId": updateID, "text": m.Text, "chat": chat, "from": from}
	if m.InboxID != "" {
		record["inbox_id"] = m.InboxID
	}
	if m.IsNote {
		record["is_note"] = true
	}
	if m.HasAttachments {
		record["has_attachments"] = true
	}
	s.mu.Lock()
	s.messages = append(s.messages, record)
	s.mu.Unlock()
}

func (s *sdkBot) HistorySeen() []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]any{}, s.history...)
}

func (s *sdkBot) CommandsSeen() []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]any{}, s.commands...)
}

// callMyCommands goes through the bot's methods, which retry the transient, as
// an author would (G19).
func (s *sdkBot) callMyCommands(ctx context.Context, bot *chaskybot.Bot, call MyCommandsCall) error {
	var scope *chaskybot.BotCommandScope
	if call.Scope != nil {
		scope = &chaskybot.BotCommandScope{Type: call.Scope.Type}
	}
	switch call.Method {
	case "setMyCommands":
		commands := make([]chaskybot.BotCommand, len(call.Commands))
		for i, c := range call.Commands {
			commands[i] = chaskybot.BotCommand{Command: c.Command, Description: c.Description}
		}
		return bot.SetMyCommands(ctx, chaskybot.SetMyCommandsParams{Commands: commands, Scope: scope, LanguageCode: call.LanguageCode})
	case "getMyCommands":
		commands, err := bot.GetMyCommands(ctx, chaskybot.MyCommandsParams{Scope: scope, LanguageCode: call.LanguageCode})
		if err != nil {
			return err
		}
		wire := make([]any, len(commands))
		for i, c := range commands {
			wire[i] = map[string]any{"command": c.Command, "description": c.Description}
		}
		s.mu.Lock()
		s.commands = append(s.commands, wire)
		s.mu.Unlock()
		return nil
	default:
		return bot.DeleteMyCommands(ctx, chaskybot.MyCommandsParams{Scope: scope, LanguageCode: call.LanguageCode})
	}
}

func (s *sdkBot) CallsSeen() []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]any{}, s.calls...)
}

// callBot makes one organization-bot call and records its result in wire names
// (SCHEMA.md, callsSeen).
func (s *sdkBot) callBot(ctx context.Context, bot *chaskybot.Bot, e *chaskybot.Event, call BotCall) error {
	wireChat := func(c chaskybot.Chat) map[string]any {
		w := map[string]any{"id": c.ID, "type": c.Type}
		if c.Title != "" {
			w["title"] = c.Title
		}
		if c.Surface != "" {
			w["surface"] = c.Surface
		}
		return w
	}
	var result any
	switch call.Method {
	case "findChats":
		chats, err := bot.FindChats(ctx, chaskybot.FindChatsParams{Email: call.Email, Phone: call.Phone})
		if err != nil {
			return err
		}
		list := []any{}
		for _, c := range chats {
			list = append(list, wireChat(c))
		}
		result = map[string]any{"chats": list}
	default:
		var note *chaskybot.Note
		var err error
		if call.Method == "note" {
			note, err = e.Note(ctx, call.Text, chaskybot.NoteOptions{
				InboxID: call.InboxID, SuggestedReply: call.SuggestedReply, OriginUpdateID: call.OriginUpdateID,
			})
		} else {
			chatID := call.ChatID
			if chatID == "" {
				chatID = e.ChatID
			}
			note, err = bot.Client().SendNote(ctx, chaskybot.SendNoteParams{
				ChatID: chatID, Text: call.Text, InboxID: call.InboxID,
				SuggestedReply: call.SuggestedReply, OriginUpdateID: call.OriginUpdateID,
			})
		}
		if err != nil {
			return err
		}
		result = map[string]any{"note_id": note.NoteID, "chat": wireChat(note.Chat)}
	}
	s.mu.Lock()
	s.calls = append(s.calls, map[string]any{"updateId": e.Update.ID, "method": call.Method, "result": result})
	s.mu.Unlock()
	return nil
}

func (s *sdkBot) CallbacksSeen() []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]any{}, s.callbacks...)
}

// buildKeyboard builds a case's keyboard with the SDK's helpers, as an author
// would (G18).
func buildKeyboard(spec []wireButtonsRow) *chaskybot.InlineKeyboardMarkup {
	var rows [][]chaskybot.InlineKeyboardButton
	for _, row := range spec {
		var buttons []chaskybot.InlineKeyboardButton
		for _, b := range row {
			if b.URL != nil {
				buttons = append(buttons, chaskybot.URLButton(b.Text, *b.URL))
			} else {
				buttons = append(buttons, chaskybot.CallbackButton(b.Text, b.CallbackData))
			}
		}
		rows = append(rows, chaskybot.Row(buttons...))
	}
	return chaskybot.InlineKeyboard(rows...)
}

func wireKeyboard(markup *chaskybot.InlineKeyboardMarkup) any {
	if markup == nil {
		return nil
	}
	rows := []any{}
	for _, row := range markup.InlineKeyboard {
		buttons := []any{}
		for _, b := range row {
			wire := map[string]any{"text": b.Text}
			if b.CallbackData != "" {
				wire["callback_data"] = b.CallbackData
			}
			if b.URL != "" {
				wire["url"] = b.URL
			}
			buttons = append(buttons, wire)
		}
		rows = append(rows, buttons)
	}
	return map[string]any{"inline_keyboard": rows}
}

func wireAttachment(a chaskybot.Attachment) map[string]any {
	wire := map[string]any{
		"file_id":   a.FileID,
		"kind":      a.Kind,
		"file_name": a.FileName,
		"mime_type": a.MimeType,
		"file_size": a.FileSize,
		"url":       a.URL,
	}
	if a.Width != 0 {
		wire["width"] = a.Width
	}
	if a.Height != 0 {
		wire["height"] = a.Height
	}
	if a.Duration != 0 {
		wire["duration"] = a.Duration
	}
	return wire
}

func countBytes(ctx context.Context, c *chaskybot.Client, a chaskybot.Attachment) (int64, error) {
	body, err := c.Download(ctx, a)
	if err != nil {
		return 0, err
	}
	defer body.Close()
	return io.Copy(io.Discard, body)
}

func (s *sdkBot) recordError(err error) {
	reported := ReportedError{Message: err.Error()}
	var api *chaskybot.APIError
	if errors.As(err, &api) {
		reported.Code, reported.HasCode = api.Code, true
	}
	s.mu.Lock()
	s.errs = append(s.errs, reported)
	s.mu.Unlock()
}

func (s *sdkBot) recordWarning(message string) {
	s.mu.Lock()
	s.warns = append(s.warns, message)
	s.mu.Unlock()
}
