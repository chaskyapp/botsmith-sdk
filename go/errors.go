package chaskybot

import (
	"errors"
	"fmt"
	"time"
)

// APIError is a failure the server described in its envelope.
type APIError struct {
	// Code is the flow control. Never branch on Description: the server
	// declares it readable and stable, but not enumerated.
	Code        int
	Description string
	Method      string
	// RetryAfter is how long the server asked us to wait (G11). Zero when the
	// envelope carried no usable parameters.retry_after.
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s failed: %d %s", e.Method, e.Code, e.Description)
}

// TransportError means the request never produced an envelope: network, DNS,
// cancellation, or a body that was not JSON. Its message is already redacted;
// Unwrap still reaches the original so errors.Is(err, context.Canceled) works.
type TransportError struct {
	Method string
	cause  error
}

func (e *TransportError) Error() string {
	return fmt.Sprintf("%s could not reach the server: %s", e.Method, e.cause)
}
func (e *TransportError) Unwrap() error { return e.cause }

// DownloadError means downloading an attachment answered something other
// than 2xx. It is not an APIError: the media store has no envelope. A 403 or
// 404 usually means the URL expired, and it cannot be renewed: there is no
// getFile (G14).
type DownloadError struct {
	// Status is the HTTP status the media store answered.
	Status int
	// URL is the attachment's URL without its query, which may hold a
	// signature.
	URL string
}

func (e *DownloadError) Error() string {
	return fmt.Sprintf("download of %s failed: HTTP %d", e.URL, e.Status)
}

// UsageError is raised locally, before spending a request.
type UsageError struct{ Message string }

func (e *UsageError) Error() string { return e.Message }

type errorClass int

const (
	classTransient errorClass = iota
	classTerminal
	classBusiness
	// classPaused is a 403 SMITHS_DISABLED from the poll: an administrator
	// turned BotSmith off for the organization. The bot keeps polling, slowly.
	classPaused
)

type errorSource int

const (
	sourcePoll errorSource = iota
	sourceCall
)

// classify decides what the SDK does with a failure (§10.2, G7).
//
// Classification reads the code and WHICH CALL produced it, never the
// description. A 403 while polling means this bot is barred from polling at all
// and is terminal; a 403 from a send means that one chat is not ours and the
// bot lives on. Reading the method is both correct and immune to a description
// the server never promised to keep enumerated.
//
// The ONE exception is a 403 from the poll whose description is SMITHS_DISABLED
// (§10.1): the server declares it a pause, and stopping on it would leave the
// bot dead with nothing to restart it.
func classify(err error, source errorSource) errorClass {
	var api *APIError
	if errors.As(err, &api) {
		switch {
		case source == sourcePoll && api.Code == 403 && api.Description == DescSmithsDisabled:
			return classPaused
		// A 429 is "not yet", from any source: never terminal, never dropped (G11).
		case api.Code >= 500 || api.Code == 429:
			return classTransient
		case source == sourcePoll && (api.Code == 401 || api.Code == 403 || api.Code == 409):
			return classTerminal
		case source == sourceCall && api.Code == 401:
			return classTerminal
		default:
			return classBusiness
		}
	}
	var usage *UsageError
	if errors.As(err, &usage) {
		return classBusiness
	}
	return classTransient
}

// retryDelay is the backoff, or what the server asked for in a 429 if that is
// longer. Waiting less only earns another 429 (G11).
func retryDelay(err error, backoff time.Duration) time.Duration {
	var api *APIError
	if errors.As(err, &api) && api.RetryAfter > backoff {
		return api.RetryAfter
	}
	return backoff
}

// Descriptions the server documents for group sends. They are for logs and for
// the author's own branching; the SDK itself never reads a description, because
// flow control is the Code (§10.1), with one exception: a 403 SMITHS_DISABLED
// from the poll (see DescSmithsDisabled).
const (
	DescBotNotAMember     = "BOT_NOT_A_MEMBER"
	DescMentionNotAMember = "MENTION_NOT_A_MEMBER"
	DescTooManyMentions   = "TOO_MANY_MENTIONS"
	DescTooManyRequests   = "TOO_MANY_REQUESTS"
	// DescMessageNotFound is a 404 from GetChatHistory or SetMessageReaction:
	// the message does not exist, was deleted, belongs to another chat, or
	// predates the bot in a group whose history mode is since_join.
	DescMessageNotFound = "MESSAGE_NOT_FOUND"
	// DescInvalidCodePoint is a 400 from SetMessageReaction: the reaction is
	// not a canonical code-point key. The SDK converts emoji itself and
	// refuses a malformed key before sending, with a UsageError starting with
	// this code (G17).
	DescInvalidCodePoint = "INVALID_CODE_POINT"
	// DescBotToBotNotAllowed is a 403 from SendMessage or SendDocument: a
	// mention of a bot, or a reply to a bot's message, that the group does not
	// allow. Bot-to-bot is off, the pair "listener hears this bot" is missing,
	// or the listener's owner has not consented (AcceptBotMessages). A business
	// error: not retried.
	DescBotToBotNotAllowed = "BOT_TO_BOT_NOT_ALLOWED"
	// DescBotToBotPaused is a 403 from SendMessage or SendDocument: the group
	// already carried 5 bot-to-bot messages since a person last wrote. It has
	// no RetryAfter: waiting does not lift it, a person writing does. Never
	// retried, and the bot lives on (G20).
	DescBotToBotPaused = "BOT_TO_BOT_PAUSED"
	// DescBotToBotUnavailable is a 503 from SendMessage or SendDocument: the
	// server could not read the group's bot-to-bot counter and refused rather
	// than risk a loop. Nothing was written; retried with the same
	// Idempotency-Key like any 5xx (G20).
	DescBotToBotUnavailable = "BOT_TO_BOT_UNAVAILABLE"
)

// Descriptions an organization bot's server adds. Like the rest, they are for
// logs and for the author's own branching: the SDK decides by Code, and every
// one of these is a business error that is never retried.
const (
	// DescChatIDInvalid is a 400: the chat id is not an organization bot's
	// <surface>:<type>:<id>. A raw id and the old botdm: form are both refused.
	// Take the id from an update and send it back as it came.
	DescChatIDInvalid = "CHAT_ID_INVALID"
	// DescMethodNotSupportedOnSurface is a 400: the method is not supported on
	// the surface the chat belongs to.
	DescMethodNotSupportedOnSurface = "METHOD_NOT_SUPPORTED_ON_SURFACE"
	// DescMethodNotSupportedForSmith is a 400: the method is not supported for
	// organization bots.
	DescMethodNotSupportedForSmith = "METHOD_NOT_SUPPORTED_FOR_SMITH"
	// DescSmithCapabilityNotGranted is a 403: the bot has not been granted the
	// capability the call needs.
	DescSmithCapabilityNotGranted = "SMITH_CAPABILITY_NOT_GRANTED"
	// DescSmithLoopPaused is a 403: the bot wrote five messages in a row in a
	// chat where no member wrote. A member writing releases it, and so do 24
	// hours. It has no RetryAfter and is never retried; the bot lives on.
	DescSmithLoopPaused = "SMITH_LOOP_PAUSED"
	// DescSmithsDisabled is a 403: organization bots are disabled. From the poll
	// it is a pause, not a stop: the runtime keeps polling every PausedRetry
	// and reports it once (§10.2). From a single call it is a business error.
	DescSmithsDisabled = "SMITHS_DISABLED"
	// DescSmithsNotAvailable is a 403: organization bots are not available.
	DescSmithsNotAvailable = "SMITHS_NOT_AVAILABLE"
	// DescSmithsExternalDisabled is a 403: external organization bots are
	// disabled.
	DescSmithsExternalDisabled = "SMITHS_EXTERNAL_DISABLED"
	// DescSmithArchived is a 403: the bot is archived.
	DescSmithArchived = "SMITH_ARCHIVED"
	// DescInboxIDRequired is a 400: the chat is an inbox:conv: one and the
	// call carried no inbox id. An event's shortcuts fill it in from the
	// message; the client does not.
	DescInboxIDRequired = "INBOX_ID_REQUIRED"
	// DescSmithFindChatsRateLimited is a 429: more than 30 findChats searches
	// a minute for one bot. It carries RetryAfter, which a retrying call
	// waits.
	DescSmithFindChatsRateLimited = "SMITH_FIND_CHATS_RATE_LIMITED"
	// DescMaildeskReplyIdempotencyConflict is a 409: a Maildesk reply repeated
	// an Idempotency-Key with another text. It is a business error and never
	// retried; the SDK makes a new key for every logical message.
	DescMaildeskReplyIdempotencyConflict = "MAILDESK_REPLY_IDEMPOTENCY_CONFLICT"
)
