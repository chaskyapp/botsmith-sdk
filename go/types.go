package chaskybot

import (
	"encoding/json"
	"time"
)

// Identifiers are strings and this package never converts one. See §9 of the
// contract: a real chat id carries the "bot:" prefix twice, so anything that
// "understands" the format well enough to split it apart breaks on a live
// server. An id is an opaque label.
//
// That includes an organization bot's chat id, which the server shapes as
// <surface>:<type>:<id> (atria:channel:…, inbox:conv:…, maildesk:ticket:…).
// Take it from an update and send it back as it came: building one from a raw
// id is answered 400 CHAT_ID_INVALID.
type (
	ChatID    = string
	UserID    = string
	MessageID = string
)

// UpdateID is the one numeric identifier: an int64 counter, one per bot.
// Gaps in the sequence are valid and are not loss.
type UpdateID = int64

type User struct {
	ID   UserID
	Name string
	// IsBot is sent in groups and absent in a 1:1, where the sender is always a
	// person; nil means "not said", which is not the same as false.
	IsBot *bool
	// Username is the person's handle inside the organization, sent only to an
	// organization bot and only when the person has one. nil means "has none",
	// which is not the same as "": both reach the bot exactly as they arrived.
	Username *string
	// Email is the sender's address, sent only to an organization bot and only
	// for a Maildesk ticket. nil means "not said", like Username.
	Email *string
}

type Chat struct {
	ID ChatID
	// Type is `private` or `group` for a personal bot; an organization bot also
	// sees `thread`, `conversation` and `ticket`. A string on purpose: a value
	// this version does not know is passed through, never rejected (G10).
	Type string
	// Surface is where the chat lives (`atria`, `inbox` or `maildesk`), sent
	// only to an organization bot; empty when absent. A string on purpose, as
	// Type is (G10).
	Surface string
	// Title is the group's name; only groups have one.
	Title string
}

// ReplyTo is the message being answered, as the server summarises it.
type ReplyTo struct {
	MessageID MessageID
	From      User
	// Truncated by the server to 500 characters.
	Text string
}

// ChatMemberState is `member` or `left`; the modes only travel while the bot is
// a member.
type ChatMemberState struct {
	Status string
	// ReadMode is `all` or `mentions`.
	ReadMode string
	// HistoryMode is `full` or `since_join`.
	HistoryMode string
}

// ChatMemberUpdated: the bot was added to a group, had its modes changed, or
// left it.
type ChatMemberUpdated struct {
	Chat Chat
	// From is who made the change.
	From     User
	Date     time.Time
	OldState ChatMemberState
	NewState ChatMemberState
}

type Message struct {
	ID   MessageID
	From User
	Chat Chat
	// The wire carries seconds since the epoch.
	Date time.Time
	// Text is empty when the message carries attachments: what was written
	// with them is Caption.
	Text    string
	ReplyTo *ReplyTo
	// Mentions are the people the message names, ids exactly as received (G12).
	Mentions []Mention
	// Mentioned is true only when THIS bot is among the mentions.
	Mentioned bool
	// Caption is the text sent with the attachments; empty when there was none.
	Caption string
	// Attachments holds at most 10 files (G14).
	Attachments []Attachment
	// AttachmentsTruncated reports that the message had more than the 10
	// attachments delivered.
	AttachmentsTruncated bool
	// ReplyMarkup is the keyboard the message carries. Only on the bot's own
	// messages: a sent message, its history, and the message of a
	// CallbackQuery (G18). Nil when it has none.
	ReplyMarkup *InlineKeyboardMarkup
	// InboxID is the inbox the message belongs to, sent only to an
	// organization bot; empty when absent. Opaque (G9).
	InboxID string
	// IsNote is true for an internal note of an organization's inbox or
	// ticket; false when the server did not say so.
	IsNote bool
	// HasAttachments is true when a Maildesk message has attachments the server
	// does not list. Such a message can arrive with an empty Text and no
	// Attachments: it reaches the text handler, not the attachment handler,
	// because there is no file to give that one. False when absent.
	HasAttachments bool
}

// Note is what SendNote returns: the id of the note and the chat it is in.
type Note struct {
	NoteID string
	Chat   Chat
}

type wireNote struct {
	NoteID string   `json:"note_id"`
	Chat   wireChat `json:"chat"`
}

// CallbackQuery is a person tapping a callback button of one of the bot's
// messages (G18).
type CallbackQuery struct {
	// ID answers it with AnswerCallbackQuery, once, within 15 minutes.
	ID string
	// From is who tapped.
	From User
	// Message is the message tapped, with the keyboard it had when tapped.
	Message *Message
	// Data is the tapped button's CallbackData, exactly as the bot set it.
	Data string
}

// ChatHistoryPage is one page of GetChatHistory, newest message first (G16).
//
// A page can hold fewer messages than the limit while HasMore is true: the
// server drops what a bot cannot read after counting the page. Only HasMore
// says whether older messages remain.
type ChatHistoryPage struct {
	Messages []Message
	HasMore  bool
}

// Attachment is a file attached to a message (G14).
//
// URL is the only way to the file: there is no getFile. It may expire within
// hours, so download it when the update arrives (Client.Download) and do not
// store it.
type Attachment struct {
	// FileID is opaque, like every identifier (G9).
	FileID string
	// Kind is image, video, audio, voice or document today. A string on
	// purpose: a kind this version does not know still arrives (G10).
	Kind     string
	FileName string
	MimeType string
	// FileSize is in bytes.
	FileSize int64
	URL      string
	// Width and Height are set for images and videos when the server knows
	// them; zero otherwise.
	Width, Height int
	// Duration is in seconds, for audio, voice and video; zero when unknown.
	Duration int
}

// Mention is one person a message names. UserID is an opaque string: the server
// checks it against the group's members, so coercing or rebuilding it loses
// the reply (G12).
type Mention struct {
	UserID UserID
	Name   string
}

type Update struct {
	ID            UpdateID
	Message       *Message
	MyChatMember  *ChatMemberUpdated
	CallbackQuery *CallbackQuery
	// Raw is the update exactly as the server sent it. For a kind this version
	// has no field for it is the only way to read it, and it still arrives (G10).
	Raw json.RawMessage
}

type Identity struct {
	ID       UserID
	IsBot    bool
	Username string
	// Mapped from the server's first_name, which is Telegram-shaped while the
	// rest of the contract is Chasky-shaped. Server request S2 in §13.
	DisplayName string
}

// WebhookInfo is what getWebhookInfo reports.
//
// An empty State means the bot has no destination registered and is still
// polling; active and suspended are the webhook states. HasSecretToken answers
// "is one configured", never "which one" — the server does not reveal it and
// neither does this.
type WebhookInfo struct {
	URL                string
	HasSecretToken     bool
	PendingUpdateCount int64
	// LastError* describe the LAST RUN of failures, not all time: a successful
	// delivery clears them. An error from three days ago beside a working
	// webhook explains nothing.
	LastErrorAt      time.Time
	LastErrorMessage string
	// State is empty while polling.
	State string
	// DeveloperKeyPreview is the preview (sk_ and six hex) of the developer key
	// the webhook was registered with: which key a rotation has to move it off.
	// Never the key and never its hash. Revoking that key suspends the webhook
	// with WEBHOOK_KEY_REVOKED.
	DeveloperKeyPreview string
}

type wireWebhookInfo struct {
	URL                 string `json:"url"`
	HasSecretToken      bool   `json:"has_secret_token"`
	PendingUpdateCount  int64  `json:"pending_update_count"`
	LastErrorDate       int64  `json:"last_error_date"`
	LastErrorMessage    string `json:"last_error_message"`
	State               string `json:"state"`
	DeveloperKeyPreview string `json:"developer_key_preview"`
}

// ChatAction is a closed set on purpose: Telegram's vocabulary is valid in
// Telegram and 400 ACTION_NOT_SUPPORTED here.
type ChatAction string

const ActionTyping ChatAction = "typing"

// Wire shapes, unexported: the domain types above are the contract.
type wireUser struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	IsBot    *bool   `json:"is_bot"`
	Username *string `json:"username"`
	Email    *string `json:"email"`
}

type wireChat struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Surface string `json:"surface"`
}

func (c wireChat) toChat() Chat {
	return Chat{ID: c.ID, Type: c.Type, Title: c.Title, Surface: c.Surface}
}

type wireMemberState struct {
	Status      string `json:"status"`
	ReadMode    string `json:"read_mode"`
	HistoryMode string `json:"history_mode"`
}

type wireMemberUpdate struct {
	Chat     wireChat        `json:"chat"`
	From     *wireUser       `json:"from"`
	Date     int64           `json:"date"`
	OldState wireMemberState `json:"old_state"`
	NewState wireMemberState `json:"new_state"`
}

type wireMessage struct {
	MessageID string    `json:"message_id"`
	From      *wireUser `json:"from"`
	Chat      wireChat  `json:"chat"`
	Date      int64     `json:"date"`
	Text      string    `json:"text"`
	Mentions  []struct {
		UserID string `json:"user_id"`
		Name   string `json:"name"`
	} `json:"mentions"`
	Mentioned            bool             `json:"mentioned"`
	Caption              string           `json:"caption"`
	Attachments          []wireAttachment `json:"attachments"`
	AttachmentsTruncated bool             `json:"attachments_truncated"`
	ReplyTo              *struct {
		MessageID string    `json:"message_id"`
		From      *wireUser `json:"from"`
		Text      string    `json:"text"`
	} `json:"reply_to_message"`
	ReplyMarkup    *wireKeyboard `json:"reply_markup"`
	InboxID        string        `json:"inbox_id"`
	IsNote         bool          `json:"is_note"`
	HasAttachments bool          `json:"has_attachments"`
}

type wireChatHistory struct {
	Messages []wireMessage `json:"messages"`
	HasMore  bool          `json:"has_more"`
}

type wireAttachment struct {
	FileID   string `json:"file_id"`
	Kind     string `json:"kind"`
	FileName string `json:"file_name"`
	MimeType string `json:"mime_type"`
	FileSize int64  `json:"file_size"`
	URL      string `json:"url"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Duration int    `json:"duration"`
}

type wireUpdate struct {
	UpdateID      int64              `json:"update_id"`
	Message       *wireMessage       `json:"message"`
	MyChatMember  *wireMemberUpdate  `json:"my_chat_member"`
	CallbackQuery *wireCallbackQuery `json:"callback_query"`
}

type wireCallbackQuery struct {
	ID      string       `json:"id"`
	From    *wireUser    `json:"from"`
	Message *wireMessage `json:"message"`
	Data    string       `json:"data"`
}

// toUpdate keeps the raw bytes: a kind without a field here still becomes an
// Update (G10).
func (u wireUpdate) toUpdate(raw json.RawMessage) Update {
	out := Update{ID: u.UpdateID, Message: u.Message.toMessage(), Raw: raw}
	if m := u.MyChatMember; m != nil {
		out.MyChatMember = &ChatMemberUpdated{
			Chat:     m.Chat.toChat(),
			From:     m.From.toUser(),
			Date:     time.Unix(m.Date, 0).UTC(),
			OldState: ChatMemberState(m.OldState),
			NewState: ChatMemberState(m.NewState),
		}
	}
	if q := u.CallbackQuery; q != nil {
		out.CallbackQuery = &CallbackQuery{ID: q.ID, From: q.From.toUser(), Message: q.Message.toMessage(), Data: q.Data}
	}
	return out
}

func (u *wireUser) toUser() User {
	if u == nil {
		return User{}
	}
	return User{ID: u.ID, Name: u.Name, IsBot: u.IsBot, Username: u.Username, Email: u.Email}
}

type wireIdentity struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	FirstName   string `json:"first_name"`
	DisplayName string `json:"display_name"`
}

func (m *wireMessage) toMessage() *Message {
	if m == nil {
		return nil
	}
	out := &Message{
		ID:   m.MessageID,
		Chat: m.Chat.toChat(),
		From: m.From.toUser(),
		Date: time.Unix(m.Date, 0).UTC(),
		Text: m.Text,

		InboxID:        m.InboxID,
		IsNote:         m.IsNote,
		HasAttachments: m.HasAttachments,
	}
	out.Mentioned = m.Mentioned
	for _, mention := range m.Mentions {
		out.Mentions = append(out.Mentions, Mention{UserID: mention.UserID, Name: mention.Name})
	}
	out.Caption = m.Caption
	out.AttachmentsTruncated = m.AttachmentsTruncated
	for _, a := range m.Attachments {
		out.Attachments = append(out.Attachments, Attachment(a))
	}
	if r := m.ReplyTo; r != nil {
		out.ReplyTo = &ReplyTo{MessageID: r.MessageID, From: r.From.toUser(), Text: r.Text}
	}
	out.ReplyMarkup = m.ReplyMarkup.toMarkup()
	return out
}

// BotCommand is a command the app offers in the bot's menu, when someone types
// "/" or taps Menu (G19). It only helps people write it: the bot still
// receives a plain text message, "/command" and whatever follows, and has to
// handle any other text too.
type BotCommand struct {
	// Command is 1 to 32 of a-z, 0-9 and _, without the slash.
	Command string
	// Description is 1 to 256 characters on one line, counted after trimming
	// spaces.
	Description string
}

// BotCommandScope says which chats a list applies to. Reserved: only
// {Type: "default"} today.
type BotCommandScope struct {
	Type string
}
