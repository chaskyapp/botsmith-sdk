package conformance

import "context"

// The contract between this runner and an SDK under test. Kept this thin on
// purpose: anything richer would let a case assert something idiomatic, and
// cases must only ever verify observable behaviour.
type ReportedError struct {
	// Code is the envelope error_code when the failure came from the API.
	Code    int
	HasCode bool
	Message string
}

type BotUnderTest interface {
	// Start begins polling and returns immediately.
	Start(ctx context.Context)
	// StartAgain calls Start a second time and reports what happened. It must
	// not block: a bot that is already running has to reject immediately, which
	// is the whole of G1.
	StartAgain() error
	// Stop cancels any in-flight poll and returns once the bot is idle.
	Stop()
	// StoppedItself reports a bot that ended on a terminal error rather than on
	// Stop.
	StoppedItself() bool
	HandlerRuns() map[int64]int
	Errors() []ReportedError
	Warnings() []string
}

// AttachmentRecorder is implemented by a bot whose attachment handler records
// what it received, translated back into wire names (SCHEMA.md,
// attachmentsSeen). Separate from BotUnderTest so a fixture need not care.
type AttachmentRecorder interface {
	AttachmentsSeen() []any
}

// HistoryRecorder is implemented by a bot that reads chat history: the ids its
// page walker yielded for each update, newest first (SCHEMA.md, historySeen).
type HistoryRecorder interface {
	HistorySeen() []any
}

// MessageRecorder is implemented by a bot whose text handler records each
// message it received, translated back into wire names (SCHEMA.md,
// messagesSeen).
type MessageRecorder interface {
	MessagesSeen() []any
}

// CallbackRecorder is implemented by a bot whose callback handler records
// what it received, translated back into wire names (SCHEMA.md,
// callbacksSeen).
type CallbackRecorder interface {
	CallbacksSeen() []any
}

// CommandRecorder is implemented by a bot that reads the command menu: every
// list GetMyCommands returned, in order, in wire names (SCHEMA.md,
// commandsSeen).
type CommandRecorder interface {
	CommandsSeen() []any
}

// CallRecorder is implemented by a bot that makes organization-bot calls: the
// result of each one that succeeded, in wire names (SCHEMA.md, callsSeen).
type CallRecorder interface {
	CallsSeen() []any
}

type BotOptions struct {
	BaseURL        string
	Token          string
	Limit          int
	TimeoutSeconds int
	Handler        HandlerSpec
}

type Factory func(BotOptions) BotUnderTest
