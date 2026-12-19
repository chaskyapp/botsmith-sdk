package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// TestToken is a fixed credential. Never a real token; cases refer to it as
// {token}.
const TestToken = "bot:b1:" + "0000000000000000000000000000000000000000000000000000000000000000"

// token is the credential the case runs with: the one it names in bot.token,
// else the personal TestToken. An organization bot's token is the same
// kind of fixed, fake value (see SCHEMA.md).
func (c Case) token() string {
	if c.Bot.Token != "" {
		return c.Bot.Token
	}
	return TestToken
}

const defaultTimeout = 5 * time.Second

// After the exchanges run out, how long to watch for a request that should not
// come.
const idleGrace = 200 * time.Millisecond

type Failure struct {
	Where  string
	Detail string
}

func (f Failure) String() string { return f.Where + ": " + f.Detail }

// RunCase executes one runtime case and returns everything that went wrong.
// Management cases go through RunManagementCase instead.
func RunCase(c Case, factory Factory) []Failure {
	if c.Kind == "management" {
		return runManagementCase(c, NewSDKManagement)
	}
	fake := NewFakeServer(c.Exchanges)
	defer fake.Close()

	bot := factory(BotOptions{
		BaseURL:        fake.BaseURL(),
		Token:          c.token(),
		Limit:          c.Bot.Options.Limit,
		TimeoutSeconds: c.Bot.Options.TimeoutSeconds,
		Handler:        c.Bot.Handler,
	})

	timeout := defaultTimeout
	if c.Run.TimeoutMs > 0 {
		timeout = time.Duration(c.Run.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithCancel(context.Background())
	bot.Start(ctx)

	secondStartRejected := false
	if c.Bot.StartTwice {
		// Give the first Run a moment to take the loop, so the second call is
		// answering "already running" rather than winning a race.
		time.Sleep(50 * time.Millisecond)
		secondStartRejected = bot.StartAgain() != nil
	}

	stopDuration := time.Duration(-1)
	if c.Run.StopAfterMs > 0 {
		time.Sleep(time.Duration(c.Run.StopAfterMs) * time.Millisecond)
		startedStopping := time.Now()
		cancel()
		bot.Stop()
		stopDuration = time.Since(startedStopping)
	} else {
		waitForCompletion(bot, fake, timeout)
		cancel()
		bot.Stop()
	}

	failures := checkRequests(c, fake)
	failures = append(failures, checkAssertions(c, bot, secondStartRejected, stopDuration)...)
	failures = append(failures, checkAttachmentsSeen(c, bot, fake.BaseURL())...)
	failures = append(failures, checkHistorySeen(c, bot)...)
	failures = append(failures, checkMessagesSeen(c, bot)...)
	failures = append(failures, checkCallbacksSeen(c, bot)...)
	failures = append(failures, checkCommandsSeen(c, bot)...)
	failures = append(failures, checkCallsSeen(c, bot)...)
	return failures
}

// checkMessagesSeen compares exactly and in order: a dropped, renamed or
// invented field of a message is the defect this assertion exists to catch.
func checkMessagesSeen(c Case, bot BotUnderTest) []Failure {
	if c.Assert.MessagesSeen == nil {
		return nil
	}
	actual := []any{}
	if recorder, ok := bot.(MessageRecorder); ok {
		actual = recorder.MessagesSeen()
	}
	want := canonicalJSON(c.Assert.MessagesSeen)
	encoded, _ := json.Marshal(actual)
	got := canonicalJSON(encoded)
	if want == got {
		return nil
	}
	return []Failure{{Where: "assert.messagesSeen", Detail: fmt.Sprintf("expected %s, got %s", want, got)}}
}

// checkCallbacksSeen compares exactly and in order: a dropped or renamed field
// of the tap is the defect this assertion exists to catch (G18).
func checkCallbacksSeen(c Case, bot BotUnderTest) []Failure {
	if c.Assert.CallbacksSeen == nil {
		return nil
	}
	actual := []any{}
	if recorder, ok := bot.(CallbackRecorder); ok {
		actual = recorder.CallbacksSeen()
	}
	want := canonicalJSON(c.Assert.CallbacksSeen)
	encoded, _ := json.Marshal(actual)
	got := canonicalJSON(encoded)
	if want == got {
		return nil
	}
	return []Failure{{Where: "assert.callbacksSeen", Detail: fmt.Sprintf("expected %s, got %s", want, got)}}
}

// checkCommandsSeen compares exactly and in order: a reordered, dropped or
// renamed command is the defect this assertion exists to catch (G19).
func checkCommandsSeen(c Case, bot BotUnderTest) []Failure {
	if c.Assert.CommandsSeen == nil {
		return nil
	}
	actual := []any{}
	if recorder, ok := bot.(CommandRecorder); ok {
		actual = recorder.CommandsSeen()
	}
	want := canonicalJSON(c.Assert.CommandsSeen)
	encoded, _ := json.Marshal(actual)
	got := canonicalJSON(encoded)
	if want == got {
		return nil
	}
	return []Failure{{Where: "assert.commandsSeen", Detail: fmt.Sprintf("expected %s, got %s", want, got)}}
}

// checkCallsSeen compares exactly and in order: a dropped or renamed field of
// a result is the defect this assertion exists to catch.
func checkCallsSeen(c Case, bot BotUnderTest) []Failure {
	if c.Assert.CallsSeen == nil {
		return nil
	}
	actual := []any{}
	if recorder, ok := bot.(CallRecorder); ok {
		actual = recorder.CallsSeen()
	}
	want := canonicalJSON(c.Assert.CallsSeen)
	encoded, _ := json.Marshal(actual)
	got := canonicalJSON(encoded)
	if want == got {
		return nil
	}
	return []Failure{{Where: "assert.callsSeen", Detail: fmt.Sprintf("expected %s, got %s", want, got)}}
}

// checkAttachmentsSeen compares exactly, not partially: a field the SDK dropped
// or converted is the defect this assertion exists to catch (G14).
func checkAttachmentsSeen(c Case, bot BotUnderTest, baseURL string) []Failure {
	if c.Assert.AttachmentsSeen == nil {
		return nil
	}
	var actual []any
	if recorder, ok := bot.(AttachmentRecorder); ok {
		actual = recorder.AttachmentsSeen()
	}
	want := canonicalJSON(bytes.ReplaceAll(c.Assert.AttachmentsSeen, []byte("{baseUrl}"), []byte(baseURL)))
	encoded, _ := json.Marshal(actual)
	if actual == nil {
		encoded = []byte("[]")
	}
	got := canonicalJSON(encoded)
	if want == got {
		return nil
	}
	return []Failure{{Where: "assert.attachmentsSeen", Detail: fmt.Sprintf("expected %s, got %s", want, got)}}
}

// checkHistorySeen compares exactly and in order: a repeated or a missing id is
// the defect this assertion exists to catch (G16).
func checkHistorySeen(c Case, bot BotUnderTest) []Failure {
	if c.Assert.HistorySeen == nil {
		return nil
	}
	actual := []any{}
	if recorder, ok := bot.(HistoryRecorder); ok {
		actual = recorder.HistorySeen()
	}
	want := canonicalJSON(c.Assert.HistorySeen)
	encoded, _ := json.Marshal(actual)
	got := canonicalJSON(encoded)
	if want == got {
		return nil
	}
	return []Failure{{Where: "assert.historySeen", Detail: fmt.Sprintf("expected %s, got %s", want, got)}}
}

// canonicalJSON re-encodes through any, which sorts object keys, so two equal
// values print the same.
func canonicalJSON(raw []byte) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	out, _ := json.Marshal(v)
	return string(out)
}

// RunManagementCase drives a case against a specific management client, so a
// test can point it at a deliberately broken one and prove this runner checks.
func RunManagementCase(c Case, factory ManagementFactory) []Failure {
	return runManagementCase(c, factory)
}

func waitForCompletion(bot BotUnderTest, fake *FakeServer, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if bot.StoppedItself() {
			// Even a stopped bot is watched briefly: one that reports the error
			// and keeps polling is exactly the g7-409 failure this suite exists
			// to catch.
			time.Sleep(idleGrace)
			return
		}
		if fake.Exhausted() {
			time.Sleep(idleGrace)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func checkRequests(c Case, fake *FakeServer) []Failure {
	var failures []Failure
	captures := Captures{}
	observed := fake.Observed()

	// Per-request problems, collapsed at the end so one defect reads as one
	// line: the idle steady state repeats the same poll many times.
	type problem struct {
		index  int
		detail string
	}
	var problems []problem
	note := func(index int, detail string) { problems = append(problems, problem{index, detail}) }

	repeats := len(c.Exchanges) > 0 && c.Exchanges[len(c.Exchanges)-1].Repeat
	total := len(c.Exchanges)
	if repeats && len(observed) > total {
		total = len(observed)
	}

	for i := 0; i < total; i++ {
		expected := c.Exchanges[min(i, len(c.Exchanges)-1)].Expect
		if i >= len(observed) {
			note(i+1, fmt.Sprintf("expected %s %s, but the SDK never sent it",
				orDefault(expected.Method, "POST"), redact(expected.Path)))
			continue
		}
		actual := observed[i]
		if expected.Method != "" && expected.Method != actual.Method {
			note(i+1, fmt.Sprintf("expected method %s, got %s", expected.Method, actual.Method))
		}
		// The observed path carries the query string; the case declares them
		// separately so a query can be partially matched like a body.
		actualPath, actualQuery, _ := strings.Cut(actual.Path, "?")
		if expected.Path != "" {
			want := strings.ReplaceAll(expected.Path, "{token}", c.token())
			if want != actualPath {
				note(i+1, fmt.Sprintf("expected path %s, got %s", redact(want), redact(actualPath)))
			}
		}
		if len(expected.Query) > 0 {
			observed := map[string]any{}
			if values, err := url.ParseQuery(actualQuery); err == nil {
				for key := range values {
					observed[key] = values.Get(key)
				}
			}
			if reason := matchPartial(expected.Query, observed, captures, "query"); reason != "" {
				note(i+1, reason)
			}
		}
		if len(expected.Headers) > 0 {
			if reason := matchHeaders(expected.Headers, actual.Headers, captures); reason != "" {
				note(i+1, reason)
			}
		}
		if expected.WaitedAtLeastMs != nil && i > 0 {
			waited := actual.ReceivedAt.Sub(observed[i-1].ReceivedAt)
			if want := time.Duration(*expected.WaitedAtLeastMs) * time.Millisecond; waited < want {
				note(i+1, fmt.Sprintf("arrived %dms after the previous request; the server asked for at least %dms",
					waited.Milliseconds(), want.Milliseconds()))
			}
		}
		if len(expected.Body) > 0 {
			if reason := matchPartial(expected.Body, actual.Body, captures, "body"); reason != "" {
				note(i+1, reason)
			}
		}
	}

	seen := map[string][]int{}
	var order []string
	for _, p := range problems {
		if _, ok := seen[p.detail]; !ok {
			order = append(order, p.detail)
		}
		seen[p.detail] = append(seen[p.detail], p.index)
	}
	for _, detail := range order {
		indexes := seen[detail]
		where := fmt.Sprintf("request #%d", indexes[0])
		if len(indexes) > 1 {
			where = fmt.Sprintf("requests #%d-#%d (%d times)", indexes[0], indexes[len(indexes)-1], len(indexes))
		}
		failures = append(failures, Failure{Where: where, Detail: detail})
	}

	if extras := fake.Extras(); len(extras) > 0 {
		shown := make([]string, 0, 3)
		for _, e := range extras {
			if len(shown) == 3 {
				break
			}
			shown = append(shown, e.Method+" "+redact(e.Path))
		}
		more := ""
		if rest := len(extras) - len(shown); rest > 0 {
			more = fmt.Sprintf(", +%d more", rest)
		}
		failures = append(failures, Failure{
			Where: "unexpected requests",
			Detail: fmt.Sprintf("the SDK sent %d request(s) after the last declared exchange (%s%s). "+
				"The exchange list is exhaustive: nothing may follow it.", len(extras), strings.Join(shown, ", "), more),
		})
	}
	return failures
}

func checkAssertions(c Case, bot BotUnderTest, secondStartRejected bool, stopDuration time.Duration) []Failure {
	var failures []Failure

	if want := c.Assert.SecondStartRejected; want != nil && *want != secondStartRejected {
		detail := "the second Start was rejected, but this case expected it to be allowed"
		if *want {
			detail = "the second Start succeeded; the SDK now has two polls on one bot"
		}
		failures = append(failures, Failure{Where: "assert.secondStartRejected", Detail: detail})
	}

	if want := c.Assert.StoppedWithinMs; want != nil {
		switch {
		case stopDuration < 0:
			failures = append(failures, Failure{
				Where:  "assert.stoppedWithinMs",
				Detail: "this case asserts on Stop but never called it; add run.stopAfterMs",
			})
		case stopDuration > time.Duration(*want)*time.Millisecond:
			failures = append(failures, Failure{
				Where: "assert.stoppedWithinMs",
				Detail: fmt.Sprintf("Stop took %dms, over the %dms budget — it is waiting out the "+
					"server's response instead of cancelling the request", stopDuration.Milliseconds(), *want),
			})
		}
	}

	if want := c.Assert.BotStopped; want != nil && *want != bot.StoppedItself() {
		detail := "expected the bot to keep running, but it stopped on its own"
		if *want {
			detail = "expected the bot to stop on its own, but it was still running"
		}
		failures = append(failures, Failure{Where: "assert.botStopped", Detail: detail})
	}

	runs := bot.HandlerRuns()
	for _, want := range c.Assert.HandlerRuns {
		if got := runs[want.UpdateID]; got != want.Times {
			failures = append(failures, Failure{
				Where:  "assert.handlerRuns",
				Detail: fmt.Sprintf("update %d: expected %d run(s), got %d", want.UpdateID, want.Times, got),
			})
		}
	}

	errs := bot.Errors()
	for i, want := range c.Assert.ErrorsReported {
		if i >= len(errs) {
			failures = append(failures, Failure{
				Where:  "assert.errorsReported",
				Detail: fmt.Sprintf("expected an error at position %d, none was reported", i),
			})
			continue
		}
		got := errs[i]
		if want.Code != nil && (!got.HasCode || got.Code != *want.Code) {
			failures = append(failures, Failure{
				Where:  "assert.errorsReported",
				Detail: fmt.Sprintf("error #%d: expected code %d, got %d", i+1, *want.Code, got.Code),
			})
		}
		if want.Contains != "" && !strings.Contains(got.Message, want.Contains) {
			failures = append(failures, Failure{
				Where:  "assert.errorsReported",
				Detail: fmt.Sprintf("error #%d: expected it to mention %s, got %q", i+1, want.Contains, got.Message),
			})
		}
		if want.NotContains != "" {
			needle := strings.ReplaceAll(want.NotContains, "{token}", c.token())
			if strings.Contains(got.Message, needle) {
				failures = append(failures, Failure{
					Where: "assert.errorsReported",
					Detail: fmt.Sprintf("error #%d LEAKS the token. An error crossing the SDK boundary "+
						"must be redacted first.", i+1),
				})
			}
		}
	}

	// An explicit empty list means "none at all"; an absent one says nothing.
	if c.Assert.ErrorsReported != nil && len(c.Assert.ErrorsReported) == 0 && len(errs) > 0 {
		messages := make([]string, 0, len(errs))
		for _, e := range errs {
			messages = append(messages, e.Message)
		}
		failures = append(failures, Failure{
			Where:  "assert.errorsReported",
			Detail: fmt.Sprintf("expected no errors, got %q", messages),
		})
	}

	if n := c.Assert.ErrorsReportedCount; n != nil && len(errs) != *n {
		failures = append(failures, Failure{
			Where:  "assert.errorsReportedCount",
			Detail: fmt.Sprintf("expected exactly %d reported error(s), got %d", *n, len(errs)),
		})
	}

	warnings := bot.Warnings()
	for _, want := range c.Assert.Warnings {
		found := false
		for _, w := range warnings {
			if strings.Contains(strings.ToLower(w), strings.ToLower(want.Contains)) {
				found = true
				break
			}
		}
		if !found {
			failures = append(failures, Failure{
				Where:  "assert.warnings",
				Detail: fmt.Sprintf("expected a warning containing %q, got %v", want.Contains, warnings),
			})
		}
	}
	return failures
}

var botPathPattern = regexp.MustCompile(`/(?:bot|bsmt1_)[^/\s]+`)

// The runner prints paths, and paths carry the token.
func redact(text string) string {
	return botPathPattern.ReplaceAllString(strings.ReplaceAll(text, TestToken, "<TOKEN>"), "/<TOKEN>")
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
