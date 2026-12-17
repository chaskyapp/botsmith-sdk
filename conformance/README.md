# Conformance suite

The **executable source of truth** for the contract. These cases turn the
guarantees in §8 of [`../docs/00-spec.md`](../docs/00-spec.md) from prose into
tests that fail.

Each SDK brings its own runner; **the cases are shared**. Format:
[`SCHEMA.md`](SCHEMA.md).

## The rule

> A behaviour change is written as a case first, and implemented second.

A case that only passes in one language is either a badly written case or a bug
in the other two. It is never "that's how it works in that language."

And the corollary worth accepting up front: when the Go SDK lands and a case
fails, **the first hypothesis is that the case is wrong**, not Go. Cases born
from a single implementation describe that implementation. That shakeout is why
Go ships second.

## Coverage

| Case | Pins |
|---|---|
| `g2-offset-advances-when-handler-throws` | The offset is a read cursor, not a business ack |
| `g3-redelivered-update-runs-handler-once` | At-least-once delivery, deduplicated client-side |
| `g3-recreated-group-redelivers-whole-stream` | Threshold vs finite window — the window fails here |
| `g4-fresh-key-per-logical-message` | A reused key makes the server discard the second message *silently* |
| `g4-same-key-when-retrying-one-message` | A retry with a fresh key is not a retry, it is a duplicate |
| `g5-transport-error-does-not-leak-the-token` | The token is in the path, so errors are born contaminated |
| `g6-timeout-clamped-to-server-maximum` | A reasonable value must not become a 400 |
| `g6-unset-timeout-long-polls-by-default` | An unset timeout must not be short polling in a tight loop |
| `g7-401-stops-the-bot` | Terminal means terminal |
| `g7-500-retries-with-backoff` | The mirror: transient means retry |
| `g7-409-stops-and-sends-nothing-more` | Retrying a 409 is an eviction war |
| `g9-identifiers-are-re-emitted-verbatim` | Ids are strings; every coercion is a silent error |
| `g10-unknown-chat-and-update-types-reach-the-handler` | A server release must not be an outage for bots that did not update |
| `g11-429-waits-retry-after-and-resends-same-key` | A 429 is "not yet": wait what the server said, resend the same message |
| `g11-429-does-not-stop-the-bot` | The pair: a 429 at the poll is a wait, unlike a 401 at the same place |
| `g9-org-handle-is-re-emitted-verbatim-and-absent-stays-absent` | A handle "fixed" names somebody else; one filled with `""` hides that the person has none |
| `g12-mentions-are-re-emitted-verbatim` | A mention is an id the server checks; a coerced one loses the reply |
| `g16-history-pages-until-has-more-is-false` | A short page is not the end of the history; only `has_more` is |
| `g17-reaction-travels-as-its-code-point-key` | A raw emoji is a 400; a split surrogate pair is a broken reaction |
| `g17-malformed-reaction-key-is-rejected-without-a-request` | A lower-case key read as text would react with the characters `0x1f44d` |
| `g18-reply-markup-travels-in-telegram-names` | A keyboard under the SDK's own names reaches a server that ignores it: the message goes out without buttons |
| `g18-keyboard-out-of-bounds-is-rejected-without-a-request` | callback_data is counted in bytes; a refused keyboard must not cost a request |
| `g18-callback-query-reaches-its-handler` | A tap carries no message: an SDK that only reads update.message drops every tap |
| `g18-answer-callback-query-once-and-already-answered-is-not-retried` | A tap is answered once; retrying the refusal only spends quota |
| `g18-edit-message-text-travels-in-telegram-names` | An edit whose keyboard travels under another name removes the buttons instead of replacing them |
| `g18-edit-reply-markup-travels-in-telegram-names` | Changing only the buttons must not resend the text nor mark the message as edited |
| `g18-edit-without-reply-markup-removes-the-keyboard` | A null or an empty keyboard is a 400; the only removal is the missing field |
| `g18-message-not-changed-is-not-retried` | An edit that changes nothing is refused for good; retrying it only spends the chat's quota |
| `g19-set-my-commands-travels-in-snake-case-without-nulls` | A `null` or a `languageCode` is a 400: the menu is never declared |
| `g19-get-my-commands-reads-the-list-in-order` | The order is what people see; an empty menu is a list, not a crash |
| `g19-empty-list-is-sent-and-clears-the-menu` | An empty list dropped like an unset optional is a 400, and the old menu stays |
| `g19-commands-at-the-bounds-go-out` | 256 emoji are 256 characters, and 32 768 bytes are counted after trimming |
| `g19-commands-out-of-bounds-are-rejected-without-a-request` | A list the server refuses costs no request; a name is refused, never fixed |
| `g19-commands-invalid-is-not-retried` | A refused list is refused for good; retrying only spends quota |
| `g20-bot-authored-update-reaches-the-handler-whole` | A filter on bots, or a `bot:` id rebuilt, and a bot never hears its peer |
| `g20-bot-to-bot-paused-is-not-retried-and-does-not-stop-the-bot` | Only a person lifts the brake; retrying spends quota, stopping kills the bot |
| `g20-bot-to-bot-unavailable-retries-with-the-same-key` | The brake fails closed with a 503; a fresh key on the resend could post twice |
| `g19-429-on-set-my-commands-waits-retry-after` | Menu changes have their own quota; resending before `retry_after` earns another 429 |
| `g5-smith-token-is-its-own-path-segment-and-never-leaks` | An organization bot's `bsmt1_` token with a `bot` prefix is a malformed personal token: no update ever arrives; and a redaction that only knows `bot` leaks it |
| `g9-smith-chat-ids-are-re-emitted-verbatim-with-their-surface` | `<surface>:<type>:<id>` split, stripped or re-quoted addresses a chat that does not exist (`400 CHAT_ID_INVALID`) |
| `g10-smith-message-fields-reach-the-handler-and-absent-stays-absent` | A dropped `is_note` answers an internal note to the customer; a filled-in field makes a personal bot look like an organization's |
| `g17-smith-reaction-travels-as-the-emoji-itself` | An organization bot's server rejects a `0x` key; the personal conversion would never let it react |
| `g17-smith-reaction-key-is-converted-back-to-the-emoji` | A key kept from a personal bot must travel as the emoji it names, skin tone included |
| `g17-smith-malformed-reaction-is-rejected-without-a-request` | Converting back must not trust a key that is not canonical |
| `g9-origin-update-id-is-sent-on-a-reply-when-given` | The id of the update answered is a number, exactly as given |
| `g9-origin-update-id-is-never-invented` | Left out, the field is not on the wire: not a null, not a 0, not the event's id |
| `g9-origin-update-id-is-a-text-field-of-a-document` | The multipart path is built apart from the JSON methods and can forget it |
| `g20-smith-loop-paused-is-not-retried-and-does-not-stop-the-bot` | Only a member releases the pause; retrying spends quota, stopping kills the bot |
| `g9-send-note-sends-what-was-given-and-maps-the-result` | A note sent with a null or a default the author never wrote; a result that loses the note id or the surface |
| `g4-send-note-is-never-resent` | The server has no idempotency key for notes: a retried 5xx leaves the note twice in front of the team |
| `g9-event-note-defaults-the-inbox-of-the-conversation` | An `inbox:conv:` note without the inbox id is `400 INBOX_ID_REQUIRED`; one the author named must not be overridden |
| `g9-event-reply-defaults-the-inbox-of-a-conversation-only` | A shortcut that adds the inbox id on a thread, a ticket or a channel invents a field the author never wrote |
| `g9-send-message-sends-inbox-id-and-lang-when-given` | The footer language and the inbox id reach the server exactly as written |
| `g4-maildesk-reply-idempotency-conflict-is-not-retried` | A 409 is a business error of that reply: retrying resends the conflict, stopping kills a healthy bot |
| `g10-find-chats-returns-the-chats-without-personal-data` | One field sent, the chats back with only id, type and surface; an empty answer is a list, not an error |
| `g9-find-chats-needs-exactly-one-of-email-and-phone` | A search costs quota: both or neither is refused before any request |
| `g11-find-chats-429-waits-retry-after-and-searches-again` | Resending before `retry_after` only earns another 429 and burns the bot's 30 searches a minute |

The cases that run an organization bot name its token in `bot.token`
([`SCHEMA.md`](SCHEMA.md)); their paths read `/{token}/…` with no `bot` prefix.
The two `g9-origin-update-id-*` cases are a pair too: given and never invented.

The three `g7-*` cases, the two `g4-*` cases, the two `g11-*` cases and the
two `g17-*` cases are **pairs on purpose**, and so are the first two `g18-*`
cases (64 bytes of callback_data go out, 65 are refused), the two
`g18-edit-*-reply-markup-*` cases (a keyboard goes out, no keyboard is no
field) and the two `g19-commands-*-bounds-*` cases (every limit goes out,
one past it is refused). A single case can be satisfied by an SDK that is wrong in the opposite direction — one that
retries everything passes `g7-500`, one that stops on everything passes `g7-401`.
The pair is what pins the boundary.

## Validating a runner

`js/conformance/fixtures/naive-bot.ts` is a deliberately naive bot: the offset
advances only on success, no deduplication, one idempotency key forever, no
redaction, no clamping, retry everything including 401 and 409.

Cases must fail against it **for their own reason**, and the useful expectation is
not "all of them fail" — it is that each case fails exactly when its guarantee is
violated and passes when it is not. The naive bot violates G2, G3, G4, G5, G6, G7,
G10, G11, G12, G16 and G17, so those cases fail — G10 because it reads `update.message`
without checking, G11 because it neither resends after a 429 nor
waits before polling again, G12 because it has never heard of mentions, G16
because it stops reading history at the first short page, G17 because it sends
the reaction exactly as the author wrote it; it happens to re-emit identifiers correctly and to retry
a 500 correctly, so `g9-*` and `g7-500-*` pass. **That split is the better
signal**: a suite that rejects everything is as useless as one that accepts
everything, and only a mixed result shows it discriminates.

## What a runner must guarantee

Learned the first time the runner met a broken SDK, and binding on the Go and
Python runners too:

- **Isolate the code under test.** A conformance runner executes untrusted code
  by definition — an SDK with a bug is the entire point. An unhandled exception
  from the bot must fail *that case* and let the suite continue. When the JS
  runner first ran, a fixture crash killed the process at case 5 of 11 and hid
  the remaining 6: precisely the moment the report matters most.
- **Answer unexpected requests, do not hang on them.** When the SDK sends
  something past the last exchange, record it *and* reply. Leaving it to time out
  makes the case fail on a timeout, which hides *which* request was the extra one.
- **Answer every method, not just the ones in use.** Python's fake was built on
  `BaseHTTPRequestHandler`, which dispatches by method name and answers 501 for
  anything without a `do_*`. Only `do_POST` existed, so every `GET` in a case
  came back "Not Implemented" — and nothing noticed for fifteen cases, because
  the entire runtime suite is POST-only. The first case that read the dialogue
  found it.
- **Redact before printing.** The runner prints paths, and paths carry the token.
- **Group repeated failures.** Five identical "unexpected request" lines are
  noise; a count with the first few is information.

## Coverage of the guarantees

Every guarantee in §8 of the contract now has at least one case, and so does
every management requirement. The two that were open longest are worth naming,
because closing them is what the format grew for:

- **G1** makes no HTTP request at all — a second `start()` must fail locally.
  The case says `bot.startTwice`, and the runner reports whether the second call
  was rejected.
- **G8** needed the runner to interrupt the bot rather than watch it. The case
  says `run.stopAfterMs`, and the fake holds its response for five seconds so
  that a `stop()` which waits it out is unmistakable.

Both were listed as known gaps for most of this suite's life, on the grounds
that the format could not express them. It could not — until a case needed it,
which is the right moment to grow a format rather than the moment someone
imagines the need.

## Still not covered

- **`getWebhookInfo` has no case.** The format can invoke methods on the *admin*
  client (`kind: "management"`, `calls`) but has no equivalent for the runtime's
  raw client — the runtime adapter exposes a bot's lifecycle, not its methods.
  Covering it means either a third case kind or widening `calls` to reach the raw
  client. Left undone deliberately: the same rule that kept `run.stopAfterMs`
  out until a case needed it. Now one does, so this is the next thing the format
  should grow. `developer_key_preview` (server delta 26) is the newest field it
  leaves unproven.


**The management cases have not yet met a real server.** Conformance proves them
against a fake that answers what the eleven `m*` cases declare; only a live run
proves those cases describe the real thing — the gap that found `chat.id`
carrying `bot:` twice on the runtime side.

That run happens outside this repository, which ships no examples and no smoke
programs: against a deployed instance with the developer-key delta (server delta
22), using the administration collection that lives with the server.

## A note on what these cases assume

The exchange lists are exhaustive, so writing them forced a design decision worth
naming: **the runtime does not send `sendChatAction` on its own.** Typing is a
product decision — whether it helps depends on how long your bot takes — and the
author calls `ctx.typing()` when they want it. A runtime that sent it
automatically would double every bot's request count, including bots that answer
in five milliseconds where the indicator is just flicker.
