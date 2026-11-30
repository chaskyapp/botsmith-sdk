# botsmith-sdk — Client SDKs for the Chasky Bot API

**Status: implemented in TypeScript, Go and Python — 37/37 conformance each.**

Monorepo for the SDKs a bot author installs to talk to the Chasky Bot API —
filling the role `telegraf` and `python-telegram-bot` fill for Telegram.

It deliberately lives **outside** `backend-api-go`: the SDD scoped the external
consumer out of the server repo, and pulling it in would contaminate the API with
decisions that belong to each bot author.

## The three SDKs

| Delivery | Language | Package | Status |
|---|---|---|---|
| 1 | TypeScript | `@chasky/botsmith-sdk` | [`js/`](js/) — 37/37 conformance |
| 2 | Go | `.../botsmith-sdk/go` | [`go/`](go/) — 37/37 conformance |
| 3 | Python | `chasky-botsmith-sdk` | [`python/`](python/) — 37/37 conformance |

## Administration is a separate package, on purpose

The BotSmith admin surface (`/bot-management`) takes a credential that
**administers** bots — a developer key (`sk_…`) or a human session, exactly one.
Whoever holds it can create bots, rotate their tokens and point their webhooks
elsewhere. A bot author needs none of that: a bot token is the only credential
the runtime asks for.

So the admin client is not part of the SDK a bot author installs:

| | Bot author installs | Whoever administers bots installs |
|---|---|---|
| npm | `@chasky/botsmith-sdk` | `@chasky/botsmith-sdk-admin` |
| Go | `.../botsmith-sdk/go` | `.../botsmith-sdk/go/admin` |
| PyPI | `chasky-botsmith-sdk` | `chasky-botsmith-sdk-admin` |

A leaked bot token lets someone post as that one bot: bad, bounded, closed by
rotating it. A leaked developer key administers every bot its owner has —
recoverable by revoking it, but not the same incident.
Shipping both in one artifact would have put a surface its own audience cannot
use inside the package they install.

**The split outlived the reason it was made for.** It started as a consequence of
the credential: before developer keys, `/bot-management` sat behind the platform's
own secret. Server delta 22 gave every developer their own `sk_…` key, which
reopened the question as [`docs/02-developer-api.md`](docs/02-developer-api.md)
planned, and it closed with the packages still apart (D14 in §12 of the
contract). What keeps them apart now is cadence: administration follows the
server's deltas, the runtime does not, and a change in one should never force a
release of the other.

All three pass the same 37 cases. The order was TypeScript → Go → Python, for
the reason in §5 of the contract: **a conformance suite proves nothing with a
single consumer**, and Go was the cheapest second port because the team already
writes it.

Each runner is shaped like its ecosystem — a CLI, `go test`, `unittest` — and each
one carries a guard proving it can fail, because a runner that has never failed a
case is not a tested runner.

## Where to start

- **[docs/00-spec.md](docs/00-spec.md)** — the contract: purpose, surface,
  guaranteed and delegated semantics, identifiers, errors and redaction,
  decisions, and requests to the server.
- **[docs/01-organization.md](docs/01-organization.md)** — how that contract
  survives three implementations without drifting: layout, what is invariant and
  what is idiomatic, conformance suite, versioning, work order.
- **[conformance/](conformance/)** — 37 shared cases that turn the guarantees
  into failing tests. They get written **before** any SDK, and every guarantee in
  the contract has at least one.

## Running conformance

| | Command |
|---|---|
| TypeScript | `cd js && npm run conformance` |
| Go | `cd go && go test ./conformance/ -count=1` |
| Python | `cd python && .venv/bin/python -m unittest conformance.test_conformance` |

`-count=1` matters for Go: its test cache does not hash the shared case files,
so without it a changed case can report `ok (cached)` having run nothing.

Conformance proves an SDK against a fake that answers what the cases declare.
Whether the cases describe the **real** server is checked outside this
repository, against a running instance: the library ships no examples and no
smoke programs. A case written from a misreading of the spec passes conformance
and fails there.

**All three were run against a live server (2026-09-09) and printed the same
wire shape** — same `chat.id` with its doubled `bot:` prefix intact, same types
on every field, same reading of `date` as seconds. Only `update_id` and
`message_id` differ, because they were different messages. Three independent
mappings agreeing against the real server is what the conformance suite alone
could not establish.

For bots in group chats — read modes, mentions, `my_chat_member` and rate
limits — see [Groups](#groups) below.

## The three things that matter most

1. **One process per bot, and starting up displaces whoever was there.** Since
   2026-09-08 the server returns `409 CONFLICT_POLLING`, and it is the **old**
   poll that dies. The SDK stops on a `409` and **never retries**: retrying puts
   two instances into an eviction war. Losing the poll does not lose messages.
2. **The offset always advances**, even when the handler fails. It is a read
   cursor, not a business acknowledgement.
3. **The token travels in the path** and leaks into logs through the transport.
   Every error leaving the SDK is redacted.

## Groups

A bot can live in group chats, not only in the 1:1 a person opens with it.

**Who puts it there.** Its owner allows it first, from administration: the
`allowgroups` command (`disallowgroups` undoes it and also takes the bot out of
every group it is in). Then a **group admin** adds it, and chooses two things
for that group:

| Choice | Values | What it means |
|---|---|---|
| Read mode | `all`, `mentions` | Every message from a person, or only the ones that mention the bot, reply to one of its messages, or are a command (`/start`, or `/start@its_username` — never `/start@another_bot`) |
| History | `full`, `since_join` | Whether it may read, and react to, what was said before it joined (see [History and reactions](#history-and-reactions)) |

At most 10 bots per group. Messages from bots never reach a bot, in a group or
in a 1:1, so two bots cannot answer each other forever.

**What an update looks like in a group.** The same five fields as a 1:1, plus
these (named as in TypeScript; Go and Python use their own casing):

| Field | |
|---|---|
| `chat.type` | `"group"`, with `chat.title` |
| `from.isBot` | `false` on what people write |
| `mentions` | the **people** the message mentions, `{userId, name}`; absent when none |
| `mentioned` | `true` only when the message mentions **this** bot |
| `replyToMessage` | the message being answered: `{messageId, from, text}`, text cut at 500 |

When the bot is added, has its modes changed, or leaves a group, it receives a
`my_chat_member` update, with no message: who did it, and the old and new
`{status, readMode, historyMode}`. To see it, register the catch-all handler,
which runs for every update — including kinds this version of the SDK has no
type for yet, which arrive with their raw form instead of being dropped (G10).

**Commands in a group.** A command handler runs for `/start` and for
`/start@its_username` (any case), and never for `/start@another_bot` or a bare
`/start@`: those reach the text handler as plain text, because in read mode
`all` the server delivers them to every bot in the group. The SDK learns its
own username from `getMe`, once, the first time a suffixed command arrives
(G13).

**Sending to a group.** The same `sendMessage`, to the group's chat id. To
mention someone, pass `mentions` as `{ "<name as it appears in your text>":
"<user id>" }` — only active people of the group, at most 20. The SDK never
sends the field empty (G12).

| | TypeScript | Go | Python |
|---|---|---|---|
| Every update | `bot.on("update", fn)` | `bot.HandleUpdate(fn)` | `@bot.on_update` |
| Membership change | `update.myChatMember` | `update.MyChatMember` | `update.my_chat_member` |
| Reply with mentions | `ctx.reply(text, { mentions })` | `ev.ReplyWith(ctx, text, chaskybot.ReplyOptions{Mentions: m})` | `event.reply(text, mentions=...)` |
| Allow groups | command `allowgroups`, `BotView.allowGroups` | `admin.CommandAllowGroups`, `BotView.AllowGroups` | command `"allowgroups"`, `BotView.allow_groups` |

**New errors**, all business errors returned to the caller (the bot lives on):

| Code | Description | When |
|---|---|---|
| 403 | `BOT_NOT_A_MEMBER` | The group exists but this bot is not an active member (it was removed) |
| 400 | `MENTION_NOT_A_MEMBER` | A mention is not an active person of the chat, or is a bot |
| 400 | `TOO_MANY_MENTIONS` | More than 20 mentions in one message |
| 400 | `REPLY_TO_MESSAGE_NOT_FOUND` | Also when replying to another bot's message |

Each SDK names these descriptions as constants. The SDK itself still decides
only by code (§10.1 of the contract); the constants are for the author's own
handling.

**Rate limits.** Per bot: 30 requests per second in total (`getUpdates` does not
count), 1 message per second per chat with a burst of 5, and 20 per minute per
group. Over the limit the server answers `429 TOO_MANY_REQUESTS` with
`retry_after` in seconds, and writes nothing. The SDK waits at least that long
and resends the same message with the **same** `Idempotency-Key`, so the retry
can never post twice; a `429` never stops the bot (G11). A send that is still
refused after the SDK's attempts reaches the author as an error carrying the
wait the server asked for.

## Files

A person can send a bot a document, a photo, a video, an audio or a voice
note, in a 1:1 or in a group. Such a message arrives with an **empty `text`**:
what they wrote goes in `caption`, and the files in `attachments` (at most 10;
`attachmentsTruncated` says there were more). It goes to the **attachment
handler**, never to the text or command handlers (G14).

| Field | |
|---|---|
| `fileId` | opaque, like every id |
| `kind` | `image`, `video`, `audio`, `voice` or `document`; a free string |
| `fileName`, `mimeType`, `fileSize` | as stored; size in bytes |
| `url` | where to download it. **It may expire within hours**: download on arrival, do not store it. There is no `getFile` |
| `width`, `height`, `duration` | only when the server knows them |

The download helper streams the file from `url` exactly as received and never
sends the bot token, which the media store has no business seeing. A non-2xx
answer is a download error with the status; `403` or `404` usually means the
url expired.

| | TypeScript | Go | Python |
|---|---|---|---|
| Attachment handler | `bot.on("attachment", fn)` | `bot.HandleAttachment(fn)` | `@bot.on_attachment` |
| Download | `await client.download(a)` → `ReadableStream` | `client.Download(ctx, a)` → `io.ReadCloser` | `async with client.download(a) as chunks:` |
| Download failure | `ChaskyDownloadError.status` | `*chaskybot.DownloadError` `.Status` | `DownloadError.status` |

**Sending a file.** `sendDocument` sends one file of up to **100 MB** with an
optional `caption` (1024 characters, where `mentions` name people). It streams
the file as `multipart/form-data` with a `Content-Length`, never loading it
whole into memory. The server decides the type from the bytes: PDF, docx, xlsx,
png, jpg, webp, m4a and video; anything else is `400 UNSUPPORTED_FILE_TYPE`.

- A file over 100 MB, or empty, is refused **by the SDK**, before any request,
  with a usage error naming `FILE_TOO_LARGE` or `FILE_REQUIRED`.
- The reply shortcut retries a transient failure by sending the whole file
  again, read from its start, with the **same** `Idempotency-Key`, so the
  server answers the first message instead of posting a second one.
- A `413 FILE_TOO_LARGE` from the server is never resent (G15).
- A `503 FILE_UPLOAD_UNAVAILABLE` means the server has no file storage
  configured. Like any `5xx` it is retried within the send's attempts, then
  reaches the author.

| | TypeScript | Go | Python |
|---|---|---|---|
| A file on disk | `fileFromPath(path)` | `chaskybot.FileFromPath(path)` | `InputFile.from_path(path)` |
| Bytes in memory | `fileFromBytes(data, name)` | `chaskybot.FileFromBytes(name, data)` | `InputFile.from_bytes(data, name)` |
| Reply with it | `ctx.replyWithDocument(file, { caption })` | `e.ReplyDocument(ctx, file, chaskybot.DocumentOptions{Caption: c})` | `event.reply_document(file, caption=...)` |
| Raw call | `client.sendDocument({ chatId, document })` | `client.SendDocument(ctx, params)` | `client.send_document(chat_id=..., document=...)` |

**Known limitation, Python only.** When the server answers before reading the
whole body (a `413`, or a `429` or `401` it decides from the headers) and
closes the connection, asyncio drops that answer once the upload fails to
write, so the Python SDK reports a transport error instead of the code. A
transport error is transient, so the send is retried with the same key and the
backoff, not `retry_after`. TypeScript and Go read the answer while they
upload and report the code. Files that fit in the socket buffer, a few hundred
KB, are not affected.

A file from somewhere else (an attachment being forwarded, a generated report)
is any object with a name, a size known in advance, and an `open` that yields
its bytes from the start every time it is called.

| Code | Description | When |
|---|---|---|
| 413 | `FILE_TOO_LARGE` | Over 100 MB (the SDK refuses it first) |
| 400 | `FILE_REQUIRED` | No file, or an empty one (the SDK refuses it first) |
| 400 | `UNSUPPORTED_FILE_TYPE` | A type outside the list above, detected from the bytes |
| 503 | `FILE_UPLOAD_UNAVAILABLE` | The environment has no file storage |

## History and reactions

**Reading what was said.** `getChatHistory` returns one page of a chat's
messages, **newest first**, in the same shape as the messages in updates. It
works in a 1:1 and in groups where the bot is an active member. In a group
whose history mode is `since_join` it returns nothing from before the bot
joined; with `full`, everything. Messages from the bot itself are included.

The page iterator walks every page for you: it sends the `messageId` of the
last message of each page as the next cursor and stops only when the server
says `has_more: false` (G16). A page can be **shorter than the limit while more
remain**, so do not stop on a short page if you page by hand. Pages hold up to
100 messages (50 by default); a larger limit is clamped with a warning. Break
out of the loop to stop early: a page you do not ask for is never requested.

**Reacting.** `setMessageReaction` leaves the bot's reaction on a message,
replacing the one it had; an empty string removes it. A bot has at most one
reaction per message, and asking for the one it already has changes nothing,
so the shortcut retries a transient failure safely. The bot can react to what
it can read: in a `since_join` group, a message from before it joined answers
`404 MESSAGE_NOT_FOUND`.

Reactions travel as a **code-point key**, never as the emoji: `👍🏽` is
`0x1F44D 0x1F3FD`, `❤️` is `0x2764 0xFE0F`. Pass the emoji and the SDK
converts it; a key already in that form passes through. What cannot be a key
is refused by the SDK before any request, with a usage error naming
`INVALID_CODE_POINT` (G17): a string that starts with `0x` but is not exactly
that form (`0x1f44d`), more than 16 code points, control or bidirectional
characters.

| | TypeScript | Go | Python |
|---|---|---|---|
| Every page of this chat | `for await (const page of ctx.history({ limit }))` | `pager := e.History(limit); for pager.Next(ctx) { pager.Page() }`, then `pager.Err()` | `async for page in event.history(limit=...)` |
| One page, raw | `client.getChatHistory({ chatId, beforeMessageId, limit })` | `client.GetChatHistory(ctx, chaskybot.ChatHistoryParams{ChatID: id, BeforeMessageID: m, Limit: n})` | `await client.get_chat_history(chat_id=..., before_message_id=..., limit=...)` |
| React to this message | `ctx.react("👍")` | `e.React(ctx, "👍")` | `await event.react("👍")` |
| React, raw | `client.setMessageReaction({ chatId, messageId, reaction })` | `client.SetMessageReaction(ctx, chatID, messageID, reaction)` | `await client.set_message_reaction(chat_id=..., message_id=..., reaction=...)` |
| Emoji to key | `reactionKey("👍")` | `chaskybot.ReactionKey("👍")` | `reaction_key("👍")` |

| Code | Description | When |
|---|---|---|
| 400 | `INVALID_CODE_POINT` | The reaction is not a canonical key (the SDK refuses it first) |
| 403 | `BOT_NOT_A_MEMBER` | A group where the bot is not an active member |
| 404 | `MESSAGE_NOT_FOUND` | The message or the history cursor does not exist, was deleted, is from another chat, or predates the bot in a `since_join` group |

## Rotating a developer key without cutting a webhook

A webhook is bound to the developer key that registered it. Revoke that key and
every webhook on it is suspended with `WEBHOOK_KEY_REVOKED` within seconds: a
leaked key stops delivering conversations to whoever registered a webhook with
it. The same rule means a rotation has to **move the webhooks first**.

`rebind({ from })` moves every webhook on the key `from` to the key that
authenticates the call. Only the bound key changes: the URL, the secret, the
state and the delivery in flight stay as they are, so the receiver keeps
validating the same secret and no update is lost or delayed.

1. **Create key B** in BotSmith, at `/bots/keys` on the web. Its value is shown
   once.
2. **Deploy B** wherever key A runs now, so the admin client authenticates
   with B.
3. **Call `rebind({ from: <A's preview> })` with B.** Keys are named by their
   preview, `sk_` and six hex characters, never by their value. Check `moved`.
4. **Revoke A.** Nothing is bound to it any more, so nothing is suspended.

```ts
const admin = new AdminClient({ baseUrl, developerKey: asDeveloperKey(process.env.CHASKY_DEV_KEY) }); // key B
const { moved, bots } = await admin.rebind({ from: "sk_a1b2c3" }); // key A's preview
```

With a key, `to` is omitted: the destination is always the key itself, and
naming another answers `403 WEBHOOK_KEY_MISMATCH`. A leaked key can only pull
webhooks **toward** itself, so revoking it cuts more, never less. With a session
(`bearerToken`), `to` is required.

`bots` lists only the bots moved by **this** call. Repeating it answers
`moved: 0`, because nothing is bound to `from` any more, so the call is safe to
retry. To see which key a webhook is bound to from the bot's side,
`getWebhookInfo` reports its preview in `developer_key_preview`.

| | TypeScript | Go | Python |
|---|---|---|---|
| Move webhooks to this key | `admin.rebind({ from })` | `client.Rebind(ctx, admin.RebindParams{From: from})` | `await admin.rebind(from_=...)` |
| Move them to another key (session) | `admin.rebind({ from, to })` | `admin.RebindParams{From: from, To: to}` | `await admin.rebind(from_=..., to=...)` |
| What moved on a `409 WEBHOOK_KEY_REVOKED` | `AdminError.rebound` | `Rebind` returns the result AND the error | `AdminError.rebound` |
| Key bound to this bot's webhook | `WebhookInfo.developerKeyPreview` | `WebhookInfo.DeveloperKeyPreview` | `WebhookInfo.developer_key_preview` |

`from_` carries the underscore in Python because `from` is a keyword.

| Code | Description | When |
|---|---|---|
| 400 | `WEBHOOK_KEY_SAME` | `from` and `to` are the same key |
| 400 | `INVALID_INPUT` | A preview is not `sk_` and six lowercase hex characters (a whole key is not a preview) |
| 403 | `WEBHOOK_KEY_MISMATCH` | With a key, `to` names a key other than the one authenticating. Not lost access |
| 404 | `WEBHOOK_KEY_NOT_FOUND` | A preview does not resolve to one of your keys, or `to` is not live |
| 409 | `WEBHOOK_KEY_REVOKED` | `to` was revoked while the webhooks moved. The bots in the error's result DID move, are bound to a dead key now and must be moved again |
| 422 | `WEBHOOK_KEY_REQUIRED` | With a session, `to` is missing |
| 429 | `TOO_MANY_ATTEMPTS` | The key limiter. Wait and retry |

## Decisions

**All fourteen decisions in §12 of the contract are closed.** Worth knowing
before reading it: deduplication and the poll offset are **the same single
integer** (`offset == lastSeen + 1`), verified against the server code. The SDK
keeps one number, not a data structure.

Runtime and administration are separate packages in npm and PyPI and a
subpackage of the one module in Go (D14, table above). Even where they ship
together they are not one thing: they authenticate differently, use incompatible
envelopes, and a `409` means the opposite on each. Requirements R-A through R-D
in §6 of the contract keep them apart — separate constructors, separate error
types, and no import from runtime into administration.
