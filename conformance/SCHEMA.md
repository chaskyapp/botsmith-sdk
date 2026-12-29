# Conformance case format

A case is a single JSON file under `cases/`. It is **data, not code**: every
runner reads the same file and no runner may contain case-specific logic.

## Shape

```jsonc
{
  "id":              "g2-offset-advances-when-handler-throws",  // = filename
  "contractVersion": "1.0",
  "guarantee":       "G2",              // which §8 guarantee this pins down
  "title":           "One-line summary",
  "why":             "What breaks in the real world if this fails.",

  "bot": {
    "transport": "polling",
    "token":     "bsmt1_…",     // optional: an organization bot's token
    "options":   { "limit": 50, "timeoutSeconds": 25 },
    "handler":   { "kind": "reply", "throwOnUpdateIds": [6] }
  },

  "exchanges": [
    {
      "expect":  { "method": "POST", "path": "/bot{token}/getUpdates",
                   "body": { "offset": 0 } },
      "respond": { "status": 200, "body": { "ok": true, "result": [] } }
    }
  ],

  "assert": { "botStopped": false },
  "run":    { "timeoutMs": 3000 }
}
```

## `exchanges` — the core idea

One array, in order. Each entry says **what request is expected next** and **what
the fake answers**. Two consequences worth stating, because they are what make
the format work:

1. **The list is exhaustive.** A request the SDK makes beyond the last exchange
   **fails the case**. This is what lets `g7-409-*` assert "not one more poll"
   with no special syntax: the case simply ends.
2. **Order is explicit.** Exchange *n* must be the SDK's *n*-th request. Any
   reordering is a failure.
3. **`"repeat": true` on the LAST exchange marks the idle steady state.** A bot
   that is still alive keeps long-polling forever, and those polls are correct
   behaviour — without this, every non-terminal case would fail for a reason that
   is an artifact of the format rather than a defect in the SDK. Polls past the
   list must still match that last expectation: the bot may idle, but it may not
   idle *differently*.

   Terminal cases (`g7-401`, `g7-409`) deliberately omit `repeat`, so
   exhaustiveness still catches a bot that should have stopped and did not. **The
   presence or absence of `repeat` is how a case declares whether the bot is
   supposed to survive it.**

### The token of a case

A case runs with the runner's fixed personal test token unless it names its
own in `bot.token`. `{token}` in a path or in `notContains` stands for
whichever one the case runs with. A personal token travels after `bot`, so its
paths read `/bot{token}/getUpdates`; an organization bot's token (`bsmt1_…`) is
its own path segment, so its paths read `/{token}/getUpdates`. The value is a
fixed, fake credential, never a real one.

### `expect`

- `method`, `path` — `path` is the **path only, without a query string**, and
  may contain `{token}`, substituted by the runner.
- `query` — **partial match**, like `body`: declared keys must match, undeclared
  ones are ignored, and every matcher works. Values compare as strings, since
  that is what a query string carries.

  Splitting `query` out of `path` matters more than it looks. While they were
  one field, a case had to spell out every query parameter exactly or fail, and
  could not use `$any` on one — so a case about a dialogue sequence broke
  because the client sent a `?limit=1` it had no opinion about.
- `body` — **partial match**: declared fields must match, undeclared fields are
  ignored. Use `"$absent"` to require a field is missing.
  A `multipart/form-data` body is matched as an object too: each text field is
  a string under its name, and each file part is `{ "fileName", "size" }`, the
  filename it declared and its length in bytes (G15). The file's bytes are not
  compared.
- `headers` — same partial-match rule, header names case-insensitive.
- `waitedAtLeastMs` — this request must arrive at least this many milliseconds
  after the previous request did. It is how a case says "you were told to
  wait": a 429 carries `retry_after`, and a resend that comes sooner only earns
  another 429 (G11). It is measured between arrivals, so a `delayMs` on the
  previous response counts toward it. On a `repeat` exchange it applies to
  every repetition, which is almost never what a case means: put the delayed
  request in its own exchange and repeat a plain one after it.

### `respond`

- `status`, `body` — sent verbatim.
- `transportError` — instead of a response, the fake fails the connection. The
  string is the error text, and it may contain `{url}` so a runner can reproduce
  the real-world case where the client library embeds the full URL (G5).
- `delayMs` — hold the response, for timeout and cancellation cases.
- `rawBody` — instead of `body`, send this string verbatim as
  `application/octet-stream`. It is how a case serves a file that is not an
  envelope: the media store an attachment's `url` points at (G14).

**`{baseUrl}`** in a `respond.body` string, and in `assert.attachmentsSeen`, is
replaced by the fake's own base URL (scheme, host and port, no path). It is how
a case hands the SDK a URL that leads back to the fake without knowing its
port.

## Value matchers

Anywhere inside `body` or `headers`:

| Matcher | Meaning |
|---|---|
| a literal | must equal it |
| `"$any"` | present and non-empty, value irrelevant |
| `"$absent"` | **the key must not appear at all.** An explicit `null` VIOLATES it |
| `"$capture:name"` | matches anything non-empty and remembers it as `name` |
| `"$same:name"` | must equal a previously captured `name` |
| `"$notSame:name"` | must be non-empty and differ from `name` |

Capture/same/notSame is what makes G4 expressible: a fresh `Idempotency-Key` per
logical message, the same one on a retry.

**`$absent` is about the key, not the value**, and the distinction is the whole
point of `m1`: the server rejects an explicit `null` even where a field is
optional, so "present and null" is a failure, not a synonym for absent.

This was ambiguous in the first draft, and all three runners read it differently
— JavaScript failed correctly on a `null`, while Go and Python decoded it to
`nil`/`None` and treated it as absent. Two runners silently accepted the exact
mistake the case exists to catch. It only surfaced with the third port, which is
what §5.2 of the contract predicted and the first two ports had not yet shown.

## `bot.handler`

Handler behaviour has to be declarative, because a JSON file cannot carry a
function. The vocabulary is deliberately tiny; grow it only when a case needs it.

| Field | Meaning |
|---|---|
| `kind` | `"reply"` (answer every text), `"noop"` (consume, do not answer) |
| `throwOnUpdateIds` | update ids on which the handler raises |
| `replyText` | text to send; defaults to echoing the received text |
| `mentionBack` | the reply mentions everyone the update mentioned, as `{name: user_id}`, and sends no `mentions` when the update had none (G12) |
| `recordAttachments` | registers an attachment handler that records what it received, for `assert.attachmentsSeen` (G14) |
| `downloadAttachments` | that handler also downloads every attachment with the SDK's helper, reading it to the end, and records the byte count (G14) |
| `replyDocument` | `{ "fileName", "bytes", "caption"? }`: instead of a text, the reply is that document, sent with the SDK's reply shortcut from a file of that many bytes on disk (G15) |
| `commands` | `{ "<name>": "<reply text>" }`: registers each name as a command whose handler replies with that text. Text that is not a command for this bot reaches the text handler as usual (G13) |
| `readHistory` | `{ "limit": N }`: on each text, the handler reads the chat's whole history with the SDK's page iterator, pages of `N`, and records every message id it yielded, for `assert.historySeen` (G16) |
| `react` | on each text, the handler reacts to that message with this string through the SDK's reaction shortcut, exactly as an author would write it: an emoji or a key (G17) |
| `replyKeyboard` | rows of buttons in wire names, `[[{ "text", "callback_data" } \| { "text", "url" }]]`: the text reply carries this keyboard, built with the SDK's keyboard helpers exactly as an author would. A keyboard the SDK refuses fails the handler before any request (G18) |
| `audioList` | `{ "name", "title", "durationSeconds", "fileName", "bytes" }`: on each text, the handler creates an audio list for that message and adds to it a file of that many bytes on disk, both with the SDK's shortcuts. A call that fails is reported and the add is not attempted after a failed create (G21) |
| `originUpdateId` | the reply, text or document, carries this update id as `origin_update_id`, through the SDK's reply options. Absent, nothing is passed |
| `replyInboxId`, `replyLang` | the text reply carries them as `inbox_id` and `lang`, through the SDK's reply options. Absent, nothing is passed (the shortcut may still fill in the inbox id of an `inbox:conv:` message) |
| `calls` | on each text, these organization-bot calls in order: `[{ "method": "sendNote" \| "note" \| "findChats", "chat_id"?, "text"?, "inbox_id"?, "origin_update_id"?, "suggested_reply"?, "email"?, "phone"? }]`, arguments in wire names. `sendNote` goes through the raw client, to `chat_id` or else the update's chat, and fills nothing in; `note` goes through the event shortcut; `findChats` goes through the bot's retrying method. A call that fails is reported and the next one still runs. The result of each one that succeeded goes to `assert.callsSeen` |
| `recordMessages` | the text handler records each message it receives, for `assert.messagesSeen`. Only messages that reach the text handler are recorded: one with attachments goes to the attachment handler, so a Maildesk message that only says `has_attachments` (empty text, no files) is recorded here |
| `recordCallbacks` | registers a callback handler that records each tap it received, for `assert.callbacksSeen` (G18) |
| `answerCallback` | `{ "text"?, "showAlert"? }`: registers a callback handler that answers each tap once, with the SDK's answer shortcut (G18) |
| `editCallback` | `{ "text"?, "keyboard"? }`: registers a callback handler that edits the tapped message once per tap, with the SDK's edit shortcuts. With `text`, it changes the text through editMessageText; without it, only the keyboard through editMessageReplyMarkup. `keyboard` is rows of buttons in wire names, as in `replyKeyboard`; without it, the edit removes the keyboard (G18) |
| `myCommands` | on each text, these calls in order, through the bot's command-menu methods, which retry the transient: `[{ "method": "setMyCommands" \| "getMyCommands" \| "deleteMyCommands", "commands"?, "scope"?, "language_code"? }]`, arguments in wire names. `commands` is a list of `{ "command", "description" }`, given to the SDK exactly as written; `[]` is a list, not an absent one. A call that fails is reported and the next one still runs, so one case can hold every refusal. What getMyCommands returned goes to `assert.commandsSeen` (G19) |

The handler sees **every** update, including kinds the SDK has no type for
(G10): each adapter counts runs in the SDK's catch-all hook, not in its text
handler, so `handlerRuns` reports updates that reached the author's code.
`reply` and `mentionBack` only act on updates that carry a message.

## Driving the bot itself

Two guarantees are about the bot's own lifecycle rather than about what it sends,
so a case can ask the runner to do something to it:

| Field | Meaning |
|---|---|
| `bot.startTwice` | call `start()` a second time after the first succeeds (G1) |
| `run.stopAfterMs` | wait this long, then `stop()` and measure how long it took (G8) |

`stopAfterMs` replaces the normal wait: the case ends when `stop()` returns, not
when the exchanges run out.

## `assert`

Everything that is not an observed request.

| Field | Meaning |
|---|---|
| `botStopped` | whether the bot stopped on its own by the end of the run |
| `handlerRuns` | `[{ "updateId": N, "times": M }]` — exact run counts |
| `errorsReported` | `[{ "code": N, "contains": "...", "notContains": "..." }]` — errors surfaced to the author. `contains` is how a case names an error the SDK raised locally, which has no code (G15). An explicit `[]` means none at all; an absent field says nothing |
| `errorsReportedCount` | exactly this many errors were reported, no more. `errorsReported` matches by position and never counts, so "reported once, not on every poll" needs this (G7) |
| `warnings` | `[{ "contains": "..." }]` — warnings emitted (G6, D8) |
| `secondStartRejected` | the second `start()` failed locally, without a request (G1) |
| `stoppedWithinMs` | `stop()` returned within this many milliseconds (G8) |
| `attachmentsSeen` | every run of the attachment handler, in order, compared **exactly**: `[{ "updateId", "text", "caption", "attachmentsTruncated", "attachments": [...] }]` (G14) |
| `historySeen` | every history read, in order, compared **exactly**: `[{ "updateId", "messageIds": [...] }]`, the ids as the iterator yielded them, newest first. A repeated or a missing id is the difference (G16) |
| `messagesSeen` | every message the text handler received, in order, compared **exactly**: `[{ "updateId", "text", "chat": { "id", "type", "title"?, "surface"? }, "from": { "id", "name", "is_bot"?, "username"?, "email"? }, "inbox_id"?, "is_note"?, "has_attachments"? }]`, in wire names. Every `?` field is in the record only when the SDK exposes it, so an absent one stays absent and a field invented by the SDK is the difference; `is_note` and `has_attachments` appear only as `true`, because absent means false |
| `callbacksSeen` | every run of the callback handler, in order, compared **exactly**: `[{ "updateId", "id", "data", "from": { "id", "name", "is_bot" }, "message": { "message_id", "chat_id", "text", "reply_markup" } }]`. `is_bot` is `false` when absent, `username` is present only when the SDK exposes one (an empty string included), `message` and `reply_markup` are `null` when the tap carried none, and `reply_markup` is in wire names with only the field each button uses (G18) |
| `callsSeen` | the result of every call of `bot.handler.calls` that succeeded, in order, compared **exactly**: `[{ "updateId", "method", "result" }]`, where `result` is `{ "note_id", "chat": { "id", "type", "title"?, "surface"? } }` for a note and `{ "chats": [ { "id", "type", "title"?, "surface"? } ] }` for a search, in wire names. Every `?` field is in the record only when the SDK exposes it |
| `commandsSeen` | every list getMyCommands returned, in order, compared **exactly**: `[[{ "command", "description" }]]`. A list read as empty is `[]`; a reordered or a dropped command is the difference (G19) |

`attachmentsSeen` is the one assertion that reads typed fields, so its shape is
fixed by the runner, not by the SDK: each adapter translates what its handler
received back into the wire names (`file_id`, `kind`, `file_name`, `mime_type`,
`file_size`, `url`, and `width`, `height`, `duration` only when present), plus
`downloadedBytes` when the case downloads. A field the SDK dropped, renamed or
converted shows up as a difference. `caption` is `""` when the message had none.

`notContains` is how G5 is pinned: the case asserts the token string never
appears in anything the SDK hands back.

## `run`

- `timeoutMs` — hard ceiling for the whole case. The runner stops the bot and
  evaluates.

The run ends when the exchange list is exhausted **and** the SDK is idle, or when
the bot stops on its own, or at `timeoutMs`. Whichever comes first.

## Management cases

> The case field stays `"kind": "management"` because it names the **server's**
> surface, `/bot-management`. The client packages are called *admin* because
> that names their **audience** — Chasky's own callers, not bot authors. Two
> different things, deliberately spelled differently.

The runtime is a loop; management is REST with optimistic concurrency. A case
for it declares **which methods to invoke, in order**, instead of starting a bot
and waiting.

```jsonc
{
  "id":   "m1-omits-optionals-never-sends-null",
  "kind": "management",              // absent means "runtime"
  "calls": [
    { "method": "command",
      "args": { "command": "/newbot", "expectedRevision": 0 } }
  ],
  "exchanges": [ /* same shape as a runtime case */ ],
  "assert": { "errorsReported": [] }
}
```

- `calls[].method` is the client method: `capability`, `bots`, `bot`,
  `dialogue`, `command`, `createBot`, `developerKeys`, `rebind`, `grant`.
- `calls[].args` are its named arguments, as the SDK exposes them.
- `exchanges` and the matchers work exactly as above. `repeat`, `handlerRuns`
  and `botStopped` do not apply: nothing polls.

Management adds five assertion fields:

| Field | Meaning |
|---|---|
| `errorsReported[].managementCode` | the string code from the envelope (`STALE_STATE`, …) |
| `errorsReported[].retryable` | whether re-reading and retrying is the right response |
| `errorsReported[].accessLost` | whether this means administration was revoked |
| `secretReturnedOnce` / `secretNotIn` | the revealed token reaches the return value and nowhere else |
| `resultContains` | each string is a VALUE that must appear in what the calls returned. Never a field name: names are idiomatic per language. A failure that still carries a result — `rebind` answering `WEBHOOK_KEY_REVOKED` — counts as returned: the adapter adds it to the results (M6) |

`retryable` and `accessLost` look like they break the rule against asserting
anything idiomatic, and they would if a case named an error class. They do not:
each SDK's **adapter** translates its own representation into those two
booleans, exactly as it already translates an error code today. The case states
the semantics the contract requires; how a language spells them stays its own
business.

### Why these cases exist at all

Most of G1-G9 belong to the runtime's loop. Management needs far fewer cases,
but the ones it needs are load-bearing, because the server's decoder is strict
in ways that are easy to violate differently in each language:

- **An optional field is omitted, never sent as `null`.** The server rejects a
  `null` even where the field is optional, and every language defaults
  differently — Python serialises `None` as `null`, JavaScript drops `undefined`
  but keeps `null`, Go omits a nil pointer with `omitempty`. One case pins it
  for all three.
- **Unknown and duplicate fields are rejected**, so an SDK must not "helpfully"
  add anything to a body.
- **`409 STALE_STATE` is retryable after re-reading**, while `409` on the
  runtime means stop. Same number, opposite instruction — that is why the two
  surfaces have separate error types (R-B in §6 of the contract).

## Rules for writing cases

1. A case pins **one guarantee**. If it needs two, it is two cases.
2. `why` states what breaks in production, not what the code does. It is the
   field that survives when someone wants to delete the case.
3. Never assert something idiomatic (naming, concurrency shape, error class
   names). Cases verify **observable behaviour** only — see §3 of
   `../docs/01-organization.md`.
4. A behaviour change is written here **first**, then implemented.
