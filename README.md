# botsmith-sdk — Client SDKs for the Chasky Bot API

**Status: implemented in TypeScript, Go and Python — 80/80 conformance each.**

Monorepo for the SDKs a bot author installs to talk to the Chasky Bot API —
filling the role `telegraf` and `python-telegram-bot` fill for Telegram.

It deliberately lives **outside** `backend-api-go`: the SDD scoped the external
consumer out of the server repo, and pulling it in would contaminate the API with
decisions that belong to each bot author.

## The three SDKs

| Delivery | Language | Package | Status |
|---|---|---|---|
| 1 | TypeScript | `@chasky/botsmith-sdk` | [`js/`](js/) — 80/80 conformance |
| 2 | Go | `.../botsmith-sdk/go` | [`go/`](go/) — 80/80 conformance |
| 3 | Python | `chasky-botsmith-sdk` | [`python/`](python/) — 80/80 conformance |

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

### Rotating a developer key without dropping webhooks

A bot's webhook is bound to the developer key it was registered with, and
revoking that key **suspends** the webhook. Rotating is therefore moving the
webhooks to the new key first, then revoking the old one:

1. Issue key **B** in the web portal.
2. Deploy B wherever the old key **A** was used.
3. Call `rebind` with `from` set to A's preview, **authenticated with B**. With a
   developer key, leave `to` out: the webhooks move to the key making the call.
4. Revoke A. Nothing is bound to it any more, so nothing is suspended.

Only the bound key changes — the URL, the secret and the delivery in flight do
not — so the receiver notices nothing. The key itself never reaches the
receiver.

| | TypeScript | Go | Python |
|---|---|---|---|
| Move webhooks off A | `await admin.rebind({ from: "sk_a1b2c3" })` | `client.Rebind(ctx, admin.RebindParams{From: "sk_a1b2c3"})` | `await admin.rebind("sk_a1b2c3")` |
| Which key a webhook is bound to | `(await client.getWebhookInfo()).developerKeyPreview` | `info.DeveloperKeyPreview` | `(await client.get_webhook_info()).developer_key_preview` |

`rebind` answers how many webhooks it moved and which; repeating it moves none.
A `WEBHOOK_KEY_REVOKED` failure means B was revoked while the call ran: the
webhooks **did** move and are about to be suspended, so the error carries them
(`result` in TypeScript and Python, the returned value next to the error in Go).
`from` may be an already revoked key, which is also how suspended webhooks come
back: rebind them to a live key, then reactivate them. Details in §2.3 of the
[contract](docs/00-spec.md).

All three pass the same 80 cases. The order was TypeScript → Go → Python, for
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
- **[conformance/](conformance/)** — 80 shared cases that turn the guarantees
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
limits — see [Groups](#groups) below; for buttons under a message, see
[Inline keyboards](#inline-keyboards); for the menu people open with `/`, see
[Command menu](#command-menu).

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

At most 10 bots per group. Messages from bots never reach a bot, in a 1:1 or in
a group, unless the group turned on [bot to bot](#bot-to-bot) and paired them.

**What an update looks like in a group.** The same five fields as a 1:1, plus
these (named as in TypeScript; Go and Python use their own casing):

| Field | |
|---|---|
| `chat.type` | `"group"`, with `chat.title` |
| `from.isBot` | `false` on what people write, `true` on what a paired bot writes |
| `mentions` | who the message mentions, `{userId, name}`: people, and bots that are active members (their id starts with `bot:`); absent when none |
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

## Bot to bot

Two bots in the same group can talk to each other, for example one handing a
pending task to another while the people in the group watch. It is off by
default and takes three people's say-so:

1. A **group admin** turns on bot to bot for the group and declares directed
   pairs, «A hears B». A pair is one way: «A hears B» does not let B hear A.
2. The **owner of the bot that listens** consents, from administration: the
   `acceptbotmessages` command (`refusebotmessages` withdraws it, and removes
   no group and no pair).
3. The bot that listens is active and allowed in groups.

Only **directed** messages cross: a mention of the listening bot, or a reply to
one of its messages. A bot in read mode `all` still does not receive what
another bot says to someone else. The update is the usual one with
`from.isBot: true`; the bots it mentions are in `mentions` with their `bot:`
ids, and the SDK hands it to the handler whole and sends those ids back out
exactly as they arrived (G20). Do not filter updates from bots in your own
code: the loop guard is the server's brake, below.

To speak to another bot, mention it with its `bot:` id in `mentions`, or reply
to one of its messages, exactly as with a person. If the group does not allow
it, the send answers `403 BOT_TO_BOT_NOT_ALLOWED` and nothing is written.

**The brake.** A group carries at most **5 bot-to-bot messages in a row**. The
sixth answers `403 BOT_TO_BOT_PAUSED`, writes nothing and has no `retry_after`:
waiting does not lift it, so the SDK does not retry it, and the bot keeps
running. **Any message from a person in the group releases it**, and the count
starts again. A message from a bot that mentions only people is not bot to bot
and does not count.

The brake fails closed: if the server cannot read the group's counter, a
bot-to-bot send answers `503 BOT_TO_BOT_UNAVAILABLE` and writes nothing. That is
a transient error, so the SDK resends it with the **same** `Idempotency-Key`,
like any `5xx`, and it can never post twice (G20).

| | TypeScript | Go | Python |
|---|---|---|---|
| Who wrote it | `ctx.message.from.isBot` | `ev.Message.From.IsBot` (a `*bool`) | `event.message.from_user.is_bot` |
| Owner's consent | command `acceptbotmessages`, `BotView.acceptBotMessages` | `admin.CommandAcceptBotMessages`, `BotView.AcceptBotMessages` | command `"acceptbotmessages"`, `BotView.accept_bot_messages` |
| Withdraw it | command `refusebotmessages` | `admin.CommandRefuseBotMessages` | command `"refusebotmessages"` |

| Code | Description | When | The SDK |
|---|---|---|---|
| 403 | `BOT_TO_BOT_NOT_ALLOWED` | Bot to bot is off, the pair is missing, or the listener's owner has not consented | Reports it, no retry |
| 403 | `BOT_TO_BOT_PAUSED` | 5 bot-to-bot messages since a person last wrote | Reports it, no retry, the bot lives on |
| 503 | `BOT_TO_BOT_UNAVAILABLE` | The server could not read the brake | Retries with the same `Idempotency-Key` |

Each SDK names the three descriptions as constants, like the others.

## Organization bots: the person's handle

A bot that belongs to an organization reads, in `from.username`, the handle the
person uses inside that organization. It arrives on what a person writes and on
the message a reply quotes; the `user` of a `message_reaction` carries it too,
in the update's raw form. It is absent when the person has no handle, and it is
never Chasky's global username. Personal bots never receive it, so neither does
a button tap, and mentions never carry it.

| | TypeScript | Go | Python |
|---|---|---|---|
| The handle | `ctx.message.from.username` | `ev.Message.From.Username` (a `*string`) | `event.message.from_user.username` |
| No handle | `undefined` | `nil` | `None` |

Absent is not empty: a missing handle stays missing and `""` stays `""`, and a
value the SDK finds odd is passed through as it arrived, never fixed (G9).

## Organization bots: chat ids and surfaces

An organization bot (a "smith") lives in the organization's surfaces, not only
in 1:1s and groups. Its token starts with `bsmt1_` and the SDK needs nothing
else to tell it from a personal bot's `bot:{uuid}:{secret}`: the calls, the
runtime and the shortcuts are the same ones.

**The token path.** A personal token travels as `<base>/bot<TOKEN>/<method>`.
An organization bot's token travels as `<base>/<TOKEN>/<method>`, with **no
`bot` prefix**: the server hands a segment to the organization-bot resolver
only when it starts with `bsmt1_`. It applies to every call, `sendDocument`
included, and the redaction of G5 hides a `/bsmt1_…` segment in an error like
any other token.

**Chat ids.** A chat id of an organization bot is `<surface>:<type>:<id>`:

| Surface | Chat id | New `chat.type` |
|---|---|---|
| Atria | `atria:channel:<id>` | none: the types it already had |
| Atria | `atria:dm:<bot>:<user>` (the rest may contain `:`) | none: the types it already had |
| Inbox | `inbox:thread:<opaque>` | `thread` |
| Inbox | `inbox:conv:<opaque>` | `conversation` |
| Maildesk | `maildesk:ticket:<id>` | `ticket` |

The SDK keeps it **opaque**, like every id (G9): it never parses it, builds it
or checks it. Take it from an update (`message.chat.id`) and send it back as it
came; the reply shortcuts already do. **Never build one, and never store one in
another shape**: a raw id, or the old `botdm:…` form, answers
`400 CHAT_ID_INVALID`.

**What an update adds.** All of these are absent unless the server sends them,
and absent stays absent (a value is never filled in). Only an organization bot
receives them. `surface` and `type` are plain strings, so a value this version
does not know still arrives (G10).

| Field | Meaning | TypeScript | Go | Python |
|---|---|---|---|---|
| `chat.surface` | `atria`, `inbox` or `maildesk` | `chat.surface` | `Chat.Surface` (`""` when absent) | `chat.surface` (`None`) |
| `message.inbox_id` | The inbox the message belongs to | `inboxId` | `InboxID` (`""`) | `inbox_id` (`None`) |
| `message.is_note` | An internal note | `isNote` (`true` or absent) | `IsNote` (`false`) | `is_note` (`False`) |
| `message.has_attachments` | A Maildesk message has attachments the server does not list | `hasAttachments` (`true` or absent) | `HasAttachments` (`false`) | `has_attachments` (`False`) |
| `from.email` | The sender's address, Maildesk only | `from.email` | `From.Email` (a `*string`) | `from_user.email` (`None`) |

They are read wherever a message is decoded: in updates, in `getChatHistory`
and in what `sendMessage` returns. `from.isBot` already existed.

**A message that only says `has_attachments`.** A Maildesk message can arrive
with an empty `text`, no `attachments` and `has_attachments: true`: the
attachments exist but are not listed. With no file to give the attachment
handler, it goes to the **text handler** like any message without attachments,
with `text` empty, so a handler that answers every text should check
`hasAttachments` first. It is never a crash and never a command.

**Reactions.** A personal bot's reaction travels as a code-point key (see
[History and reactions](#history-and-reactions)); an organization bot's server
validates a real emoji and rejects a `0x…` key. With a `bsmt1_` token the SDK
sends **the emoji itself**, and a canonical key you pass is turned back into the
emoji it names. The refusals of G17 (control and bidirectional characters, more
than 16 code points, a key that is not canonical) still happen before any
request, and `""` still removes the reaction.

**`origin_update_id`.** `sendMessage`, `sendDocument` (a text field of the form)
and `setMessageReaction` accept the id of the update the message answers. It is
a positive integer; it is sent only when you give it, the SDK **never fills it
in from the event**, and a negative one is refused before any request (zero
means not set).

| | TypeScript | Go | Python |
|---|---|---|---|
| Raw call | `client.sendMessage({ chatId, text, originUpdateId })` | `SendMessageParams{OriginUpdateID: id}` | `await client.send_message(..., origin_update_id=id)` |
| Reaction | `setMessageReaction({ ..., originUpdateId })` | `client.SetMessageReactionWith(ctx, chatID, messageID, reaction, chaskybot.ReactionOptions{OriginUpdateID: id})` | `await client.set_message_reaction(..., origin_update_id=id)` |
| Shortcut | `ctx.reply(text, { originUpdateId })` | `e.ReplyWith(ctx, text, chaskybot.ReplyOptions{OriginUpdateID: id})` | `await event.reply(text, origin_update_id=id)` |

The document shortcuts take it the same way (`replyWithDocument`,
`ReplyDocument`, `reply_document`).

**Errors.** All of these are answered by code and none is retried; none stops
the bot.

| Code | Description | When | The SDK |
|---|---|---|---|
| 400 | `CHAT_ID_INVALID` | The chat id is not `<surface>:<type>:<id>`: a raw id, or `botdm:…` | Reports it, no retry |
| 400 | `METHOD_NOT_SUPPORTED_ON_SURFACE` | The method does not exist on that chat's surface | Reports it, no retry |
| 400 | `METHOD_NOT_SUPPORTED_FOR_SMITH` | The method is not offered to organization bots | Reports it, no retry |
| 403 | `SMITH_CAPABILITY_NOT_GRANTED` | The bot was not granted the capability the call needs | Reports it, no retry |
| 403 | `SMITH_LOOP_PAUSED` | Five messages from the bot in a row in a chat where no member wrote; a member writing releases it, and so do 24 hours | Reports it, no retry, the bot lives on |
| 403 | `SMITHS_DISABLED` | Organization bots are disabled | From a send: reports it, no retry. From the poll it is a **pause**, not a stop: the bot reports it once and keeps polling every 30 seconds (`pausedRetry`) until BotSmith is turned back on |
| 403 | `SMITHS_NOT_AVAILABLE` | Organization bots are not available | Reports it, no retry |
| 403 | `SMITHS_EXTERNAL_DISABLED` | External organization bots are disabled | Reports it, no retry |
| 403 | `SMITH_ARCHIVED` | The bot is archived | From a send: reports it, no retry. From the poll it stops the bot, like any other `403` |
| 400 | `INBOX_ID_REQUIRED` | An `inbox:conv:` chat and no inbox id | Reports it, no retry |
| 409 | `MAILDESK_REPLY_IDEMPOTENCY_CONFLICT` | A Maildesk reply repeated an `Idempotency-Key` with another text | Reports it, no retry |
| 429 | `SMITH_FIND_CHATS_RATE_LIMITED` | More than 30 `findChats` searches a minute | Waits `retry_after`, then retries (the bot's method; the raw call does not) |

Each SDK names these descriptions as constants (`ErrorDescription.SmithLoopPaused`,
`chaskybot.DescSmithLoopPaused`, `SMITH_LOOP_PAUSED`), like the others. The
three of the next section are named the same way (`InboxIdRequired`,
`SmithFindChatsRateLimited`, `MaildeskReplyIdempotencyConflict`).

## Organization bots: notes and customer lookup

Three things only an organization bot's server offers. A personal token calling
`sendNote` or `findChats` is answered `400 BAD_REQUEST`; the SDK does not check
the kind of token first, it lets the server answer.

**`sendNote`.** Leaves an internal note, or a draft reply, in an inbox or
Maildesk chat (`inbox:thread:`, `inbox:conv:` and `maildesk:ticket:`). On an
Atria chat it is `400 METHOD_NOT_SUPPORTED_ON_SURFACE`. It returns the id of the
note and the chat it is in.

| Field | |
|---|---|
| `text` | Required, up to 4000 characters (`TEXT_REQUIRED`, `TEXT_TOO_LONG` come from the server; an empty one is refused by the SDK first) |
| `inboxId` | Required by the server on `inbox:conv:` (`400 INBOX_ID_REQUIRED`); ignored on `inbox:thread:` and Maildesk |
| `originUpdateId` | As in `sendMessage`: sent only when given |
| `suggestedReply` | `true` makes it a draft reply a member can send to the customer. It needs the organization to allow external bots and the `writeExternal` capability (`SMITHS_EXTERNAL_DISABLED`, `SMITH_CAPABILITY_NOT_GRANTED`). Sent only when true |

| | TypeScript | Go | Python |
|---|---|---|---|
| Raw call | `await client.sendNote({ chatId, text, inboxId })` | `client.SendNote(ctx, chaskybot.SendNoteParams{ChatID: id, Text: t})` | `await client.send_note(chat_id=..., text=...)` |
| Shortcut | `await ctx.note(text, { suggestedReply })` | `e.Note(ctx, text, chaskybot.NoteOptions{SuggestedReply: true})` | `await event.note(text, suggested_reply=True)` |
| Result | `{ noteId, chat }` | `*Note{NoteID, Chat}` | `Note(note_id, chat)` |

**A note is never resent.** A message goes out under an `Idempotency-Key`, so a
retry of a failure that may have reached the server cannot post it twice. The
server has no such key for notes: a second request is a second note in front of
the whole team. So a transient failure of `sendNote` (a 5xx, the network, a 429)
is **returned to the author as it is**, with no retry, in the raw call and in the
shortcut alike. After a failure that may have arrived, check the chat before
sending it again.

**The inbox id in a shortcut.** In an `inbox:conv:` chat the server needs the
inbox id, and the message being answered already carries it. When you do not give
one, `reply` and `note` use the message's own `inbox_id`, but only for a chat the
message says is an inbox conversation (`surface` `inbox`, `type` `conversation`),
never by reading the chat id, which stays opaque (G9). Anywhere else nothing is
added. One you give always wins. The raw calls never fill it in.

**`findChats`.** Finds the chats of the organization that belong to a customer,
by exactly one of `email` or `phone`. It answers up to 20 chats, each with its
`id`, `type` and `surface` and **never a name, an email or a phone**. Both or
neither is refused by the SDK before any request, and nothing else is checked:
the server normalizes the value.

| | TypeScript | Go | Python |
|---|---|---|---|
| The bot's method (retries) | `await bot.findChats({ email })` | `bot.FindChats(ctx, chaskybot.FindChatsParams{Email: e})` | `await bot.find_chats(email=...)` |
| Raw call (does not retry) | `await client.findChats({ phone })` | `client.FindChats(ctx, params)` | `await client.find_chats(phone=...)` |
| Result | `Chat[]` | `[]Chat` (empty, never nil) | `list[Chat]` |

It only reads, so the bot's method retries a transient failure, and a
`429 SMITH_FIND_CHATS_RATE_LIMITED` (30 searches a minute per bot) waits the
`retry_after` it carries. If every attempt fails, the last error reaches you.

**`sendMessage` in an inbox or Maildesk.** There the message is a reply the
**customer reads**: it needs external bots allowed and the `writeExternal`
capability, and only `chat_id`, `text`, `inbox_id` and `lang` apply (with the
`Idempotency-Key`); a `reply_to_message_id`, a thread root or embeds are
`400`. Two fields are new:

- `inboxId`: as above. Required on `inbox:conv:`, ignored elsewhere.
- `lang`: `es` or `en`, the language of the footer the server appends
  ("automatic reply from <organization>"). Anything else, or nothing, is
  Spanish. It is a free string: the SDK sends it as given, only when set, and
  does not check it.

Both go through the reply options (`ctx.reply(text, { inboxId, lang })`,
`ReplyOptions{InboxID, Lang}`, `event.reply(text, inbox_id=..., lang=...)`) and
the raw `sendMessage`. Two things to know. Five messages from the bot in a row,
with no member writing, pause the chat (`403 SMITH_LOOP_PAUSED`). And a Maildesk
reply that repeats an `Idempotency-Key` with **another** text is
`409 MAILDESK_REPLY_IDEMPOTENCY_CONFLICT`: the SDK makes one key per logical
message and never reuses it for a different one, so you meet it only if you
pass your own key. A 409 from a send is a business error of that one reply, never
retried.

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

## Audio lists

A personal bot can create a list in Chasky's audio library and fill it with
audio it produced (G21). The list belongs to **the person who asked for it**,
never to the bot: the bot sends the `message_id` of what that person wrote to
it (in the private chat, or a mention or a reply to it in a group, in the last
24 hours) and the server takes the owner from there. The list is born private,
appears in that person's lists with the bot authorized to add, and its audio
counts against their space.

| | TypeScript | Go | Python |
|---|---|---|---|
| Create, inside a handler | `ctx.createAudioList(name)` | `e.CreateAudioList(ctx, name)` | `event.create_audio_list(name)` |
| Add, inside a handler | `ctx.addAudioToList({ listId, title, duration, audio })` | `e.AddAudioToList(ctx, params)` | `event.add_audio_to_list(list_id=..., title=..., duration=..., audio=...)` |
| Add, outside one | `bot.addAudioToList(...)` | `bot.AddAudioToList(ctx, params)` | `bot.add_audio_to_list(...)` |
| Raw calls | `client.createAudioList`, `client.addAudioToList` | `client.CreateAudioList`, `client.AddAudioToList` | `client.create_audio_list`, `client.add_audio_to_list` |

- `audio` is the same kind of file as a document's: m4a, mp3, aac or wav, up to
  **25 MB**. A larger or empty one is refused by the SDK, before any request.
- A list name has up to 60 characters and a title up to 120. An audio lasts at
  most as long as a voice note (120 seconds today, plus 2 of margin).
- `duration` is what the bot declares: seconds in TypeScript and Python, a
  `time.Duration` in Go, sent in whole seconds rounded up.
- The same message answers the same list, so creating is safe to repeat. The
  shortcuts that add retry a transient failure by sending the whole file again
  under the **same** `Idempotency-Key`.
- The bot can add only while the list authorizes it and is **not shared**. Its
  owner can withdraw the authorization at any time.
- A retry of an audio its owner already removed is 404
  `AUDIO_TRACK_NOT_FOUND`: it does not come back.
- `chat.id` and user ids are not accepted anywhere: there is no way to create a
  list for someone who did not ask.

| Code | Description | When |
|---|---|---|
| 404 | `MESSAGE_NOT_FOUND` | Not a message a person addressed to this bot; the `/start` the server writes when a chat is opened does not count |
| 400 | `MESSAGE_TOO_OLD` | Older than 24 hours |
| 404 | `AUDIO_LIST_NOT_FOUND` | The list does not exist or does not authorize this bot |
| 403 | `AUDIO_LIST_SHARED` | The list is shared, so it takes no audio from a bot |
| 403 | `AUDIO_BOT_NOT_ALLOWED` | The person blocked the bot, or cannot use it |
| 400 | `AUDIO_LIST_INVALID_NAME`, `AUDIO_TRACK_INVALID_TITLE` | Empty or too long |
| 400 | `AUDIO_DURATION_REQUIRED`, `AUDIO_TOO_LONG` | No duration, or longer than a voice note |
| 400 | `AUDIO_LIST_LIMIT`, `AUDIO_TRACK_LIMIT` | The owner has 100 lists, or the list 500 audios |
| 413 | `AUDIO_TOO_LARGE` | Over 25 MB |
| 400 | `AUDIO_FORMAT_NOT_SUPPORTED` | Not m4a, mp3, aac or wav, detected from the bytes |
| 400 | `AUDIO_QUOTA_EXCEEDED` | The owner has no space left |
| 503 | `AUDIO_UNAVAILABLE`, `AUDIO_STORAGE_UNAVAILABLE` | The environment has no audio library or storage |

Organization bots do not have these methods: `400 METHOD_NOT_SUPPORTED_FOR_SMITH`.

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

An organization bot reacts with the emoji itself instead of the key; see
[Organization bots: chat ids and surfaces](#organization-bots-chat-ids-and-surfaces).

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

## Inline keyboards

**Sending buttons.** A keyboard is rows of buttons, top to bottom, under one of
the bot's messages. A **callback button** carries `data` back to the bot when
tapped; a **url button** opens an `https` link and the bot is not told. Pass
the keyboard to `sendMessage` or `sendDocument`, or to the reply shortcuts. It
travels in Telegram's names, `reply_markup: {"inline_keyboard": [[...]]}` with
`callback_data` or `url`, and in `sendDocument` as a text field holding that
JSON (G18).

The server's limits: 1 to 10 rows, 1 to 8 buttons a row, 50 in all; a button's
text has 1 to 64 characters after trimming spaces; each button has exactly one
of `data` and `url`; `data` is at most 64 **bytes**; a url is absolute `https`
with a host and no credentials, up to 2048 bytes. A keyboard outside them is
refused **by the SDK**, before any request, with a usage error naming the code
the server would answer. TypeScript and Python check it when it is built, and
again when sent; Go when it is sent.

**Answering a tap.** A tap arrives as an update with `callback_query` and no
`message`. It reaches the **callback handler** with its `data`, who tapped, and
the message tapped, keyboard included; the text and command handlers never see
it. The runtime never answers on its own: answer it **once**, with nothing, a
brief notice (`text`, up to 200 characters), or the same text as an alert the
person must dismiss. An unanswered tap keeps its loading state for 15 seconds.
A second answer is `400 CALLBACK_QUERY_ALREADY_ANSWERED`: reported, never
retried. A transient failure of the answer is retried like any other.

**Editing the message.** `editMessageText` changes the text of one of the bot's
messages, and its keyboard with it; `editMessageReplyMarkup` changes only the
buttons, leaves the text alone and does not mark the message as edited. In
both, as in Telegram, an edit **without** `reply_markup` removes the keyboard:
the SDK leaves the field out, never sends it as `null` or empty. The text and
the keyboard are checked like in `sendMessage`. An edit that changes nothing is
`400 MESSAGE_NOT_CHANGED`, and a text edit of a message with attachments is
`400 MESSAGE_CANT_BE_EDITED`: reported, never retried. Since a transient
failure is retried, a `MESSAGE_NOT_CHANGED` right after one can mean the first
attempt landed.

**Write the text so it stands without the buttons.** A server that predates
this phase ignores `reply_markup` and posts the message with no keyboard. A
message that says "tap below" and shows nothing below is a dead end.

| | TypeScript | Go | Python |
|---|---|---|---|
| Build a keyboard | `inlineKeyboard([callbackButton("Yes", "vote:yes"), urlButton("Results", url)])` | `chaskybot.InlineKeyboard(chaskybot.Row(chaskybot.CallbackButton("Yes", "vote:yes"), chaskybot.URLButton("Results", url)))` | `inline_keyboard([callback_button("Yes", "vote:yes"), url_button("Results", url)])` |
| Reply with it | `ctx.reply(text, { replyMarkup })` | `e.ReplyWith(ctx, text, chaskybot.ReplyOptions{ReplyMarkup: kb})` | `await event.reply(text, reply_markup=kb)` |
| Callback handler | `bot.on("callback_query", fn)` | `bot.HandleCallbackQuery(fn)` | `@bot.on_callback_query` |
| The tap's data | `ctx.callbackQuery.data` | `e.Query.Data` | `event.callback_query.data` |
| Answer it | `ctx.answer({ text, showAlert: true })` | `e.Answer(ctx, chaskybot.AnswerOptions{Text: t, ShowAlert: true})` | `await event.answer(text, show_alert=True)` |
| Edit the text | `ctx.editText(text, { replyMarkup })` | `e.EditText(ctx, text, kb)` | `await event.edit_text(text, reply_markup=kb)` |
| Edit only the buttons | `ctx.editReplyMarkup(kb)` | `e.EditReplyMarkup(ctx, kb)` | `await event.edit_reply_markup(kb)` |
| Remove the keyboard | `ctx.editReplyMarkup()` | `e.EditReplyMarkup(ctx, nil)` | `await event.edit_reply_markup()` |
| Raw calls | `client.answerCallbackQuery`, `client.editMessageText`, `client.editMessageReplyMarkup` | `client.AnswerCallbackQuery`, `client.EditMessageText`, `client.EditMessageReplyMarkup` | `client.answer_callback_query`, `client.edit_message_text`, `client.edit_message_reply_markup` |

| Code | Description | When |
|---|---|---|
| 400 | `REPLY_MARKUP_INVALID` | The keyboard's shape is outside the limits (the SDK refuses it first) |
| 400 | `CALLBACK_DATA_TOO_LONG` | A button's data is over 64 bytes (the SDK refuses it first) |
| 400 | `BUTTON_URL_INVALID` | A button's url is not absolute `https` with a host (the SDK refuses it first) |
| 400 | `CALLBACK_QUERY_ALREADY_ANSWERED` | The tap was already answered |
| 400 | `CALLBACK_QUERY_NOT_FOUND` | The tap is unknown, another bot's, or older than 15 minutes |
| 400 | `MESSAGE_NOT_CHANGED` | The edit leaves the text and the keyboard as they were |
| 400 | `MESSAGE_CANT_BE_EDITED` | A text edit of a message with attachments |

## Command menu

The app shows a bot's commands when someone types `/` in a chat with it, or
taps «Menu». The bot declares that list with `setMyCommands`, as in Telegram;
it is **not** derived from the handlers registered with `command()`. The menu
only helps people type: choosing `/puesto` writes `/puesto ` in the box, and
the bot receives a plain text message, which a command handler can take. Any
other text still arrives (G19).

`setMyCommands` replaces the whole menu, in the order people see it, and `[]`
clears it, like `deleteMyCommands`; `getMyCommands` reads it back. Sending the
list the server already has changes nothing and spends no quota, so a bot can
declare its menu on every start. A change has its own quota, six in a row and
then one every ten seconds: the bot's methods retry a `429` after
`retry_after`, and any other transient failure, because resending the whole
list is always safe.

The server's limits: up to 100 commands; a name of 1 to 32 characters of
`a-z`, `0-9` and `_`, without the slash; a description of 1 to 256 characters
on one line, counted after trimming spaces; 32 KB of names and descriptions in
all; no repeated names. A list outside them is refused **by the SDK**, before
any request, with a usage error naming the code the server would answer. A
name is refused, never fixed: `/menu` and `Menu` would store a command the
author did not write. `scope` and `language_code` are reserved: only
`{"type": "default"}` and an empty language are accepted today, and anything
else is refused locally rather than dropped.

A server without the menu answers these methods with a `404` that has no
envelope. The SDK reads it as a transport error and retries it before giving
up, so a bot that declares its menu on start should catch that error, log it
and keep running.

| | TypeScript | Go | Python |
|---|---|---|---|
| Declare the menu | `await bot.setMyCommands([{ command: "menu", description: "..." }])` | `bot.SetMyCommands(ctx, chaskybot.SetMyCommandsParams{Commands: cmds})` | `await bot.set_my_commands([BotCommand("menu", "...")])` |
| Read it | `await bot.getMyCommands()` | `bot.GetMyCommands(ctx, chaskybot.MyCommandsParams{})` | `await bot.get_my_commands()` |
| Clear it | `await bot.deleteMyCommands()` | `bot.DeleteMyCommands(ctx, chaskybot.MyCommandsParams{})` | `await bot.delete_my_commands()` |
| Raw calls, no retry | `client.setMyCommands`, `client.getMyCommands`, `client.deleteMyCommands` | `client.SetMyCommands`, `client.GetMyCommands`, `client.DeleteMyCommands` | `client.set_my_commands`, `client.get_my_commands`, `client.delete_my_commands` |

| Code | Description | When |
|---|---|---|
| 400 | `COMMANDS_INVALID` | More than 100 commands, a bad description, over 32 KB, or not a list (the SDK refuses it first) |
| 400 | `COMMAND_NAME_INVALID` | A name outside `^[a-z0-9_]{1,32}$` (the SDK refuses it first) |
| 400 | `COMMAND_DUPLICATED` | A name used twice (the SDK refuses it first) |
| 400 | `SCOPE_NOT_SUPPORTED` | A scope other than `default` (the SDK refuses it first) |
| 400 | `LANGUAGE_CODE_NOT_SUPPORTED` | A non-empty `language_code` (the SDK refuses it first) |

## Reading a webhook delivery

The server delivers a webhook as an HTTPS `POST` whose body is one update, in
the shape of one `getUpdates` result element, with the secret in the header
`X-Chasky-Bot-Api-Secret-Token`. The SDK does not run an HTTP server; it gives
your own handler the two pieces it needs (spec §11):

| | Go | TypeScript | Python |
|---|---|---|---|
| Check the secret (constant time) | `chaskybot.VerifyWebhookSecret(r.Header, secret)` | `verifyWebhookSecret(req.headers, secret)` | `verify_webhook_secret(headers, secret)` |
| Read the body into an `Update` | `chaskybot.ParseUpdate(body)` | `parseUpdate(body)` | `parse_update(body)` |

Do not decode the body into `Update` yourself: its `date` is a time and the wire
carries a number. `Raw` / `raw` keeps the delivery as it arrived.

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
