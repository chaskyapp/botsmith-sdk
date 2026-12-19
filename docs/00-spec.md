# Chasky Bot API Client SDK — Specification

Status: **specification. No code yet.** Every decision in §12 is closed, so
implementation can start; §6 of `01-organization.md` has the work order.

Last updated: 2026-09-09.
Reference server: `backend-api-go`, branch `cc-jose-nieto/botapi`.
Field evidence: `~/Desktop/pepibot/main.go` (554 lines of Go, stdlib only), a
client that runs against Chasky and Telegram simultaneously to compare the two
contracts.

---

## 1. Purpose

A bot author who wants to talk to Chasky today has to write, by hand and before
their first line of actual logic:

- the long-poll loop and its retry,
- the `offset` arithmetic,
- deduplication by `update_id`,
- generating and reusing the `Idempotency-Key`,
- redacting the token out of transport errors,
- clamping `limit`/`timeout` to the server's maximums,
- and mapping an `{ok, result}` envelope to typed errors.

That is pepibot's 554 lines **before answering a single message**. All of it is
infrastructure, not product: every author will rewrite the same thing, and every
one of them will get the same five details wrong.

The SDK exists so the author writes only this:

> "when a text message arrives, reply X."

That is exactly the job `telegraf` and `python-telegram-bot` do for Telegram.

### Non-purpose

- **It is not a Telegram client.** No portability is promised for code written
  against Telegram (§4).
- **It does not live in `backend-api-go`.** The SDD scoped the external consumer
  out of the server repo deliberately: pulling it in would contaminate the API
  with decisions that belong to each bot author.
- **It invents no guarantee the server does not give.** Everything the server
  does not promise is delegated explicitly and in writing (§8).

---

## 2. The server as it stands today

What follows is descriptive, not aspirational: it is the contract the SDK is
written against.

### 2.1 Token surface (Bot API)

Local base URL: `http://localhost:54250/api/v1` — the whole server lives under
`/api/v1` because nexus prepends `Settings.PathPrefix`.

```
POST <base>/bot<TOKEN>/getMe
POST <base>/bot<TOKEN>/getUpdates
POST <base>/bot<TOKEN>/sendMessage
POST <base>/bot<TOKEN>/sendChatAction
POST <base>/bot<TOKEN>/getWebhookInfo
POST <base>/bot<TOKEN>/setMyCommands
POST <base>/bot<TOKEN>/getMyCommands
POST <base>/bot<TOKEN>/deleteMyCommands
POST <base>/bot<TOKEN>/createAudioList
POST <base>/bot<TOKEN>/addAudioToList
```

The token travels **in the path** and is the **only** credential. These routes
are public: they require neither `x-secret` nor a session. Token format:
`bot:{uuid}:{64-hex-secret}` — split it on the **last** `:`, because the `botID`
already contains one.

**Organization bots ("smiths")** authenticate with `bsmt1_{32 hex}_{43
base64url}`, on the same routes. The path segment is built from the token as
follows, and it is the only place the SDK reads a token's shape:

```
personal token  bot:{uuid}:{secret}   →  POST <base>/bot<TOKEN>/<method>
smith token    bsmt1_{hex}_{secret}   →  POST <base>/<TOKEN>/<method>      (no "bot")
```

The server hands a segment to the smith resolver **only** when it starts with
`bsmt1_`, so a smith token with the usual `bot` prefix reads as a malformed
personal token and the bot never receives an update. The rule covers every call,
`sendDocument` included. Redaction (§10.3) covers `/bsmt1_…` too. A smith's chat
ids, fields, reactions and errors are in the README, "Organization bots: chat ids
and surfaces".

Envelope:

```
Success:  { "ok": true,  "result": ... }
Error:    { "ok": false, "error_code": N, "description": "..." }
```

`error_code` mirrors the HTTP status. `description` is a stable human-readable
string meant for logs — it is **not** a flow-control mechanism.

Observed codes: `400` `BAD_REQUEST` / `TEXT_REQUIRED` / `ACTION_NOT_SUPPORTED` /
`REPLY_TO_MESSAGE_NOT_FOUND`, `401` `TOKEN_INVALID`, `403` `BOT_SUSPENDED` /
`CHAT_FORBIDDEN`, `404` `CHAT_NOT_FOUND`, `409` `CONFLICT_POLLING` (§3.1), `500`
`INTERNAL_ERROR`.

Message projection (the only one, deliberately thin — the domain `Message` has
~40 fields and none of the others leak):

```
BotMessage { message_id, from{id, name}, chat{id, type}, date, text }
```

`date` is in **seconds**, not milliseconds.

`getMe` returns `{ id, is_bot: true, username, first_name }`.

Server limits and defaults (configurable; these are the defaults):
`BOTAPI_UPDATES_MAX_LIMIT=100`, `BOTAPI_UPDATES_MAX_TIMEOUT=30` seconds,
`BOTAPI_STREAM_MAXLEN=10000`. Per request: `offset` absent or `0` acknowledges
nothing, `limit` defaults to `100`, `timeout` defaults to `0`. Negative values,
wrong types and an explicit `limit:0` are `400`; values above the maximum are
**clamped silently**.

### 2.2 Human-session surface

```
POST <base>/bot/register                  (X-Botapi-Platform-Key, server-to-server)
POST <base>/bots/{botID}/conversation     (human session — the "/start")
GET  <base>/bots/search/{query}           (human session)
```

Two properties of these that the SDK does not call but a caller has to know
(server delta 15, verified 24/24 in the app):

- **The directory search matches the WHOLE handle, not a prefix, and has no
  pagination**: the result is zero bots or one. `cc-herm` finds nothing;
  `cc-hermes-assistant` finds that bot. The reason is not simplicity — prefix
  search let anyone **harvest the directory** by walking `a`, `b`, `c` and
  enumerate every public bot. Exact matching means you can only confirm a handle
  you already knew.
- **The opener answers `404`, not `403`, when a private bot is not yours.** A
  `403` would confirm the bot exists and turn the opener into an oracle for
  handles, right after exact search closed that door. A private bot must be
  indistinguishable from one that does not exist.

### 2.3 BotSmith surface (management)

```
GET  <base>/bot-management/capability
GET  <base>/bot-management/bots
GET  <base>/bot-management/bots/{id}
GET  <base>/bot-management/dialogue
GET  <base>/bot-management/developer-keys
POST <base>/bot-management/commands
POST <base>/bot-management/webhooks/rebind
PUT  <base>/bot-management/administrators/{id}
```

Credentials: **exactly one of a developer key (`sk_…`, in `X-Chasky-Dev-Secret`)
or a human session (bearer or cookie)** — never both: the server answers 401 to a
request carrying two rather than choosing. No `X-Secret` since the developer-key
delta, which made the group public at the routing layer with its own guard.
Nothing to do with the bot token. Different envelope: `{ok, data}` on success and
`{ok:false, error:{code}}` on failure, served `no-store`.

Codes: `INVALID_INPUT` 400, `UNAUTHORIZED` 401, `FORBIDDEN` 403, `NOT_FOUND` 404,
`STALE_STATE` 409, `QUOTA_EXCEEDED` 422, `TOO_MANY_ATTEMPTS` 429,
`UNAVAILABLE`/`RECOVERY_REQUIRED` 503. Server delta 26 adds the `WEBHOOK_KEY_*`
codes below.

`POST /commands` is not CRUD: it is a **conversational state machine** with
optimistic concurrency control. Body:
`{operationID, expectedRevision, command, value?, botID?, expectedCredentialVersion?}`.
Command vocabulary: `/newbot`, `/mybots`, `/help`, `/cancel`, `value`, `select`,
`name`, `description`, `issue`, `rotate`, `revoke`, `archive`, `unarchive`,
`publish`, `unpublish`, `webhook`, `unwebhook`, `/keys`, `newkey`, `revokekey`,
`confirm`. (Until 2026-09-11 this list also lacked `publish`, `unpublish`,
`webhook` and `unwebhook`, which the server already had.)

#### Developer keys (server delta 22)

A developer key is the credential a third party uses from their own code. It is
issued, listed and revoked through the same dialogue, and the server keeps only
its SHA-256 hash plus a publishable preview — `sk_` and six hex characters, 24
of the secret's 256 bits — so that an owner can recognise a key they hold.

- **Issue:** `/keys` → `newkey` → `value` (a label, up to 64 bytes, may be empty)
  → `confirm`. The confirm answers `KEY_CREATED`, lands on step `keys`, and
  carries **`data.developerKey` — `{value, ownerID, createdAt}` — exactly once.**
  A replay of that confirm, same `operationID`, does not reveal it again and sets
  `recoveryRequired: true`: the key exists and is unrecoverable, so the owner
  revokes it and issues another.
- **List:** `GET /developer-keys` answers a **list** — the first management
  response whose `data` is not an object — of `{preview, label?, createdAt,
  revokedAt?}`. Revoked keys are included, as the record that they existed. No
  hash and no value, ever.
- **Revoke:** `/keys` → `revokekey` → `value` (the preview; a whole key is also
  accepted and trimmed to its preview) → `confirm`, answering `KEY_REVOKED`.
  Revoking **seals** `revokedAt` instead of deleting, and the key stops working
  on the very next request: resolution reads storage every time, with no cache.
  A preview that is unknown, belongs to another owner or is already revoked ends
  the operation **rejected, not pending**, and answers the same in all three
  cases so that previews cannot be enumerated.
- **Scope:** a key reaches only its owner's bots, and a foreign bot answers `404`,
  not `403`. It opens nothing outside `/bot-management`. Logging out everywhere
  or resetting the password does **not** kill keys: a key dies only by revocation.
- `capability` announces `developerKeysEnabled`, so a client does not offer a
  menu that always fails.

#### Webhooks and the key that registered them (server delta 26)

A bot's webhook is bound to the developer key it was registered with, and
**revoking that key suspends every webhook bound to it** (`WEBHOOK_KEY_REVOKED`).
Updates pile up in the stream meanwhile; none is lost. The key never travels to
the webhook's receiver, which still validates only the secret.

The runtime's `getWebhookInfo` reports which key that is as
`developer_key_preview` — the preview, never the key or its hash (§11) — so a bot
can tell which key a rotation has to move it off without a session.

`POST /webhooks/rebind` moves every webhook bound to one key onto another:

```
POST <base>/bot-management/webhooks/rebind
{ "from": "sk_a1b2c3", "to": "sk_d4e5f6" }
-> 200 { "moved": 2, "bots": [ { "id", "name", "username", "webhookState" } ],
         "messageCode": "WEBHOOK_KEY_REBOUND" }
```

- Both keys go by **preview**. Only the bound key changes: the URL, the secret,
  the webhook state and the delivery in flight do not, so the receiver notices
  nothing.
- **With a developer key, `to` is omitted** (or is the caller's own key): the
  webhooks move to the key making the call. Naming any other key is
  `WEBHOOK_KEY_MISMATCH` 403. A leaked key can therefore only pull webhooks
  towards itself, which makes revoking it cut more, never less. A session names
  `to`, a live key of the owner, or gets `WEBHOOK_KEY_REQUIRED` 422.
- `from` may be live or revoked, which is also how webhooks suspended by a
  revocation come back: rebind them to a live key, then `reactivatewebhook`.
- `bots` lists only what **this** call moved. Repeating it moves nothing and
  answers `moved: 0`.
- `WEBHOOK_KEY_SAME` 400 when `from == to`; `WEBHOOK_KEY_NOT_FOUND` 404 when a
  preview does not resolve to a key of the caller.
- **`WEBHOOK_KEY_REVOKED` 409 is a failure that still moved webhooks.** The
  target key was revoked mid-call; the envelope carries the same `data` a
  success does, and those webhooks are suspended within seconds. The SDK hands
  that `data` to the caller with the error (M6).

**Rotating a key without dropping a webhook** — the procedure the SDK documents:

1. Issue key B (in the web portal, or with the `newkey` dialogue).
2. Deploy B wherever A was used.
3. Call `rebind` with `from` set to A's preview, **authenticated with B**.
4. Revoke A. Nothing is bound to it any more, so nothing is suspended.

---

## 3. What pepibot discovered, and the SDK has to solve

Each of these six is a trap an author steps into once, in production, and spends
a while understanding. They are ordered by how much they hurt.

### 3.1 One consumer per bot — the server now evicts

**This changed on 2026-09-08** (commit `d4526381` in `backend-api-go`, spec
`docs/sdd/botapi/botsmith/14-poll-exclusion.md`). The previous text of this
section described the system's worst failure mode; today it describes a contract.

**Before**: two simultaneous `getUpdates` calls on the same bot **split** the
updates — each path received half, with no error and no log — because both polls
used the same consumer name and `XREADGROUP` distributes. From the outside it
looked like "a bot that sometimes doesn't answer," and nothing in the logs
explained it.

**Now**: there is a per-bot lock (`botapi:poll:<botID>`) and `getUpdates` returns
**`409 CONFLICT_POLLING`**. Chasky mirrors Telegram, which cuts off with
`409 Conflict: terminated by other getUpdates request`.

Three details of the mechanism the SDK needs, none of which follow from "there is
a 409":

1. **The arriving poll EVICTS the incumbent.** The lock is taken unconditionally
   (`SET` without `NX`), so **the `409` goes to the OLD poll**, not the new one.
   The server chose this because the common case is a bot restart, and making the
   process that just booted wait would be a daily tax to prevent a configuration
   accident that gets fixed once.

   A direct and non-obvious consequence: **`start()` is not an innocent
   operation.** Starting the SDK evicts whoever is polling that bot. In a
   deployment with two replicas, starting the second kills the first.

2. **Losing the poll does NOT lose messages.** The evicted poll returns **zero**
   entries — not the ones it had already read: delivering half would be the same
   silent split with fewer elements — and those entries stay **unacknowledged**,
   so the instance that evicted it picks them up. The SDK has to do nothing. The
   author will ask anyway, which is why it is written down here.

3. **The lock has a short TTL and is renewed per slice**; it does not span the
   whole poll. A process that dies frees the bot in seconds rather than waiting
   out the 30-second maximum. For the SDK that is good operational news:
   restarting a bot is fast.

**Verified live on 2026-09-09.** A smoke-test bot left polling was displaced by
a second one and received a real `409 CONFLICT_POLLING` from the server; the SDK
stopped, retried nothing, and reported which code it was. The whole of §3.1 is
now evidence rather than a reading of the server's spec.

**What the SDK must do with the `409`: stop, not retry.** It is terminal, like
`401`. A client's natural reflex is to retry anything that looks transient, and
here that reflex is catastrophic: two retrying instances enter an **eviction
war** — each displacing the other, neither processing anything — and the result
is worse than the silent split this change was meant to fix. Recorded as
guarantee **G7** (§8.1) and as a mandatory conformance case.

**And the message matters.** A `409` does **not** mean "misconfiguration": in a
rolling deployment it is the normal, correct flow, and the old instance should
die cleanly. The SDK says *"another instance took over polling for this bot; this
one is stopping"*, not *"configuration error"*. Telling a deploy apart from an
accident is impossible at the moment of the `409` — they are identical — and
pretending otherwise would be lying to the author.

### 3.2 The offset must ALWAYS advance

Even for an update already seen, one the handler could not process, or one that
blew the handler up. If the offset only advances on success, the bot gets stuck
retrying the same update forever and — worse — never sees the ones behind it.

This is the rule most easily broken when written by hand, because "I only
acknowledge what I processed correctly" sounds right. It is not: Chasky's
`offset` is **not** a business acknowledgement, it is a read cursor.

### 3.3 Delivery is at-least-once

The same `update_id` can come back: the client died between replying and
advancing the offset, or the entry stayed in the PEL. The `update_id` is **not**
reassigned on redelivery. Deduplication is the client's responsibility.

### 3.4 A fresh `Idempotency-Key` per logical message, the same one when retrying THAT message

It is a Chasky extension; Telegram does not know this header. It applies only to
`sendMessage`, and is scoped **per bot**, never per chat.

The trap: reusing a key across different messages makes the server return the
first result and **silently discard the second**. The call answers `200` with a
valid `BotMessage`. It looks like it worked. It did not.

Also, on a retry the **key wins over the body**: retrying the same K with
different text returns the original snapshot before the new content is even
validated.

### 3.5 The token leaks into logs through the transport

Because it travels in the path, the HTTP client embeds the full URL in its own
errors. A `connection refused` is enough to write the credential into a log.
Nobody has to log carelessly: logging the error is enough.

The server already redacts `/bot<token>/` in its own logs. **The client has to do
the same on the outside**, and that is the SDK's job, not the author's: the
author does not know the error carries a URL inside.

### 3.6 Identifiers are strings, and fields are named differently

`chat.id`, `from.id` and `message_id` are **strings** in Chasky and **numbers** in
Telegram. The sender is `from.name` in Chasky and `from.first_name` in Telegram.

The hard consequence: **a Telegram SDK does not work against Chasky without
modification.** Changing the base URL is not enough. This is the evidence behind
the foundational decision in §4.

pepibot solved it with a `flexID` type that remembers the shape an identifier
arrived in and re-emits it the same way. **That type is an artifact of running
both platforms in one binary, and must NOT be ported to the SDK** (§9).

---

## 4. The foundational decision — Chasky-native, not Telegram-compatible

**CLOSED (D2): native.** With a distinction that matters: native in the **types**,
familiar in the **mental model**.

### Why not compatible

Mimicking a Telegram SDK's API promises something the contract cannot deliver —
"port your bot almost untouched." The identifiers have a different type. A
numeric `chat_id` finds nothing in Chasky; a quoted one is rejected by Telegram.
Keeping up the façade forces coercion everywhere, and every identifier coercion
is a **silent error**: it throws nothing, it points at the wrong chat or at none.

And the list of differences does not stop at the types:

| | Telegram | Chasky |
|---|---|---|
| `chat.id`, `from.id`, `message_id` | number | **string** |
| sender name | `first_name` | **`name`** |
| concurrent poll | explicit `409` | **explicit `409`** — now matches |
| `Idempotency-Key` | does not exist | required by discipline |
| `sendChatAction` | broad vocabulary | **`typing` only** |
| attachments, media, buttons | yes | **not in v1** |
| `setWebhook` on the token surface | yes | **no, deliberately** (§11) |

An author who brings a Telegram bot and finds an API that looks similar but fails
differently is worse off than one who finds an honest, different API. False
familiarity costs more than a declared difference.

**Note (2026-09-08):** the concurrent-poll `409` went from difference to match
(§3.1). That **does not reopen this decision**. The row that makes a Telegram SDK
fail against Chasky is the first one — `string` versus number — not this one: one
more match in a table of seven does not change that identifiers have a different
type, and identifier coercion is still a silent error. What the `409` does buy is
that **error classification** (§10.2) moves closer to Telegram's, which makes
porting error handling cheaper. That is a real saving, and it is not the
foundational decision.

### What is borrowed

The **mental model**, which is what actually ports: updates with a monotonic
`update_id`, `offset` as a cursor, `chat_id` as a destination, and handler
composition (`bot.on(...)`, middleware). A telegraf author recognises the shape
in five minutes even though not one line is reused.

That is 80% of the porting benefit with none of the type fiction.

---

## 5. Decision — the three SDKs and their order

**CLOSED (D1): three of them — TypeScript, Go and Python — in one monorepo,
delivered in the order TypeScript → Go → Python.**

### 5.1 Why TypeScript first

1. **The SDK's audience is not the backend team.** They are third parties writing
   bots. The reference points in this space — `telegraf`, `python-telegram-bot` —
   are JS and Python.
2. **The marginal value is higher in JS, and pepibot proves it.** Today a Go
   author talks to Chasky in 554 lines of standard library with no dependencies,
   and the file that demonstrates it already exists. A JS author faces those same
   554 lines **plus** discovering the six traps in §3 alone.
3. **The rest of the product is already JS.** Next.js frontend, enterprise
   portal. The same toolchain the team already operates.
4. **The future webhook is Node.** When outbound webhooks exist (§11), the bot's
   HTTP handler will mostly live in a serverless runtime.

And a distinction that is not cosmetic: it is written **in TypeScript**, and the
published `.d.ts` files are **part of the public contract**, not documentation.
Having `sendChatAction({ action: "upload_photo" })` fail in the editor rather
than as a `400 ACTION_NOT_SUPPORTED` in production is half the SDK's value,
because half the traps in §3 are shape traps.

### 5.2 Why Go second

The adoption argument favoured Python — it has nothing today, and LLM-backed bots
are mostly Python. A more urgent argument wins: **the conformance suite (§6 of
`01-organization.md`) proves nothing with a single consumer.**

A suite run by one implementation does not validate the contract; it validates
that implementation against itself. Only the **second** port surfaces the cases
where the suite was ambiguous, where the "contract" was really a detail of how
the first one did it, and where a guarantee was written in prose that admitted
two readings.

Go comes before Python because **half the work is already written** in pepibot
and because the same team that maintains the server maintains it, without a
context switch. It is the cheapest second port, and the second port is what turns
conformance into something real.

### 5.3 Why Python third

It brings the most adoption and carries the least contract risk, because it
arrives with the contract already shaken out by two implementations. Arriving
third does not diminish it: it makes it the cheapest of the three.

### 5.4 pepibot's role

**It is neither promoted to `go/` nor demoted to an example.** Its function
differs from an SDK's: it is the only client that runs against **Chasky and
Telegram at once**, and that comparison is what makes the differences in §4
visible. A Chasky-native SDK loses exactly that capability.

It is the **conformance client** used while designing the contract: the minimal
stdlib implementation that exercises the server contract end to end. The Go SDK
was written looking at it, not derived from it (D5, §12). It lives **outside this
repository**: examples and reference clients do not ship with the library.

---

## 6. Decision — minimal surface and packaging

**CLOSED (D14): runtime and administration are separate packages in npm and
PyPI, and a subpackage of the one module in Go.** It replaced D13, which had put
both surfaces in one artifact per language as subpaths
(`@chasky/botsmith/management`); §12 keeps the record of both.

| | Runtime | Administration |
|---|---|---|
| npm | `@chasky/botsmith-sdk` | `@chasky/botsmith-sdk-admin` |
| Go | `.../botsmith-sdk/go` | `.../botsmith-sdk/go/admin` |
| PyPI | `chasky-botsmith-sdk` (imports `chasky_botsmith`) | `chasky-botsmith-sdk-admin` (imports `chasky_botsmith_admin`) |

**Runtime — the bot runtime (first delivery).** Credential: the token, in the
path. Surface: `getMe`, `getUpdates`, `sendMessage`, `sendChatAction`, plus all
the scaffolding in §7.

**Administration — later, and only on demand.** Credential: **a developer key or
a human session, exactly one**. Surface: the `/bot-management` endpoints.

**Why apart, now that developer keys exist.** The first split was about the
credential: before server delta 22 the admin surface needed the platform's own
secret, and that had no place inside the package a bot author installs. Developer
keys removed that reason. What remains is cadence: administration follows the
server's deltas, while the runtime is stable, and in one artifact every change to
the admin surface would force a release — or a major bump — of the package bot
authors run 24/7. Go accepts that coupling because the module is its unit of
versioning and a subpackage is the natural shape there.

### Why the two surfaces stay separate on the inside

Sharing an artifact does **not** make them one thing. They remain two distinct
systems that happen to talk about the same object, and the contrast is verified
against the server:

| | Runtime | Management |
|---|---|---|
| Credential | token in the **path** | developer key **or** human session, exactly one |
| Route | `/bot<TOKEN>/sendMessage` | `/bot-management/commands` |
| Server auth | `IsPublic: true, NoRequiresAuthentication: true` + `ResolveBotToken` | `IsPublic: true, NoRequiresAuthentication: true` + `ResolveDeveloperKey` |
| Success envelope | `{ok, result}` | `{ok, data}` |
| Error envelope | `{ok:false, error_code, description}` | `{ok:false, error:{code}}` |
| Error code type | **number** (`409`) | **string** (`"STALE_STATE"`) |
| Shape | REST with methods | state machine with CAS |
| Who runs it | the bot process, 24/7 | a human, once |

From that come **four implementation requirements**, not suggestions. They are
what keeps a shared artifact from reintroducing the problems separation avoided:

**R-A. Separate constructors — never one that accepts both credentials.**
`createBot({ token })` and `new AdminClient({ developerKey })` (or
`{ bearerToken }`). Never a single constructor taking a bot token *or* an
administration credential: that was the real risk, and it survives intact inside
one package if allowed. With two constructors, sending an administration
credential from the bot process is something you have to write on purpose again.

It matters because the damage is asymmetric: a leaked **token** lets an attacker
send messages as that bot — bad, bounded, closed by rotating; a leaked
**developer key** administers every bot its owner has — creates them, rotates
their tokens, points their webhooks elsewhere — and that is not the same incident.

**R-B. Distinct error types per surface.** `ChaskyApiError` (runtime, numeric
`code`) and `ManagementError` (management, string `code`). They share no base
class carrying a common `code` field.

This is the requirement that neutralises the worst risk of sharing a package:

| `409` on… | Code | Means | The client must |
|---|---|---|---|
| Runtime | `CONFLICT_POLLING` | another instance evicted you | **stop**, never retry |
| Management | `STALE_STATE` | your `expectedRevision` is stale | **re-read and retry** |

**Same number, opposite instruction.** With a shared error type, an
`if (err.code === 409) retry()` written for management and reused in the runtime
puts two instances into the eviction war of §3.1. With distinct types, that `if`
does not compile against the wrong surface. The envelopes already differ, so
separate types fall out of the contract rather than out of discipline.

**R-C. The runtime imports nothing from administration.** Verifiable with
a test, not a convention. That keeps management code out of the bundle for anyone
who only runs a bot, and writes the dependency direction down.

**R-D. They share no code today, in any language; anything they ever share lives
in an internal module** (`core/`, `internal/`, `_core/`): token redaction,
backoff, HTTP client. Never envelopes, never error types, never credentials. **If
that module appears and starts growing, it is a sign that something meant to stay
separate is leaking.**

### Delivery order

The runtime ships first and administration later. In npm and PyPI they are
separate packages, so neither waits for the other. In Go the admin package travels
in the same module, and it is already in `go/v0.1.0`, ahead of the server delta it
calls.

**Why BotSmith is not urgent:** almost every author creates the bot **once**, by
hand, in the portal. Automating it serves one concrete case — CI provisioning
bots per environment — and until that case exists it is surface being maintained
unused.

### Naming standard

For any future subpath the standard is **the role in one word, in the contract's
own vocabulary**: `management` because it mirrors `/bot-management`, the route it
consumes. No new vocabulary is invented when the server already named the
surface.

---

## 7. The SDK's API surface

A contract sketch, not an implementation: signatures and types, no bodies.

It is written in TypeScript because that is the first delivery (§5). **Go and
Python do NOT transliterate it**: they port the invariants and adopt their own
ecosystem's shape. What is invariant and what is idiomatic lives in
`01-organization.md` §3, and it is the rule that keeps the Python SDK from
reading like badly translated TypeScript.

### 7.1 Domain types

```ts
type ChatID    = string;  // "bot:{botID}:{userID}"  — ALWAYS a string. Opaque (§9). A smith's is
                          // "<surface>:<type>:<id>" (atria:channel:…, atria:dm:<bot>:<user>,
                          // inbox:thread:…, inbox:conv:…, maildesk:ticket:…): taken from an
                          // update and re-emitted as it came, never parsed, built or checked.
type UserID    = string;  // "bot:{uuid}" or the human's id
type MessageID = string;
type UpdateID  = number;  // the ONLY numeric one. See §9.

interface BotUser    { id: UserID; name: string; isBot?: boolean;
                       username?: string;               // org bots: the person's handle there
                       email?: string }                 // smiths, Maildesk only
interface Chat       { id: ChatID; type: string; title?: string;
                       surface?: string }               // smiths: "atria" | "inbox" | "maildesk" | anything later
                                                        // type: "private" | "group" | "thread" | "conversation" | "ticket" | anything later
interface Mention    { userId: UserID; name: string }               // people only
interface BotMessage { messageId: MessageID; from: BotUser; chat: Chat; date: Date; text: string;
                       mentions?: Mention[]; mentioned?: boolean;   // mentioned: THIS bot
                       replyToMessage?: { messageId: MessageID; from: BotUser; text: string };
                       replyMarkup?: InlineKeyboardMarkup;         // only the bot's own messages
                       inboxId?: string;                           // smiths only, all four optional:
                       isNote?: boolean;                           // an internal note
                       hasAttachments?: boolean }                  // Maildesk: attachments exist, not listed;
                                                                   // text may be "" with no attachments[]
interface InlineKeyboardButton { text: string; callbackData?: string; url?: string }  // exactly one of the two
interface InlineKeyboardMarkup { inlineKeyboard: InlineKeyboardButton[][] }
interface CallbackQuery { id: string; from: BotUser; message?: BotMessage; data: string }
interface Update     { updateId: UpdateID; message?: BotMessage;
                       myChatMember?: ChatMemberUpdated;            // added, modes changed, left
                       callbackQuery?: CallbackQuery;               // a tap on a callback button (G18)
                       raw: Record<string, unknown> }               // every kind arrives (G10)
interface ChatMemberUpdated { chat: Chat; from: BotUser; date: Date;
                              oldState: ChatMemberState; newState: ChatMemberState }
interface ChatMemberState   { status: string; readMode?: string; historyMode?: string }
interface BotIdentity { id: UserID; isBot: true; username: string; displayName: string }
```

`date` arrives in seconds and is exposed as a `Date`. `displayName` is mapped from
the server's `first_name`: that asymmetry — Telegram-style `first_name` in
`getMe`, Chasky-style `name` in `from` — is a server inconsistency, and the SDK
absorbs it instead of propagating it (request S2 in §13).

### 7.2 Raw client

A 1:1 wrapper over the four methods, with no loop. It is what the runtime uses
underneath, and what anyone wanting full control needs.

```ts
class ChaskyBotClient {
  constructor(options: { token: string; baseUrl?: string; fetch?: typeof fetch });

  getMe(signal?: AbortSignal): Promise<BotIdentity>;
  getUpdates(params: { offset?: number; limit?: number; timeoutSeconds?: number },
             signal?: AbortSignal): Promise<Update[]>;
  sendMessage(params: { chatId: ChatID; text: string; replyToMessageId?: MessageID },
              signal?: AbortSignal): Promise<BotMessage>;
  sendChatAction(params: { chatId: ChatID; action: "typing" },
                 signal?: AbortSignal): Promise<true>;
}
```

A smith's token also reaches three things the personal API has not (README,
"Organization bots: notes and customer lookup"):

```ts
interface Note { noteId: string; chat: Chat }
sendMessage(params: { ...; inboxId?: string; lang?: string }, ...): Promise<BotMessage>;
sendNote(params: { chatId: ChatID; text: string; inboxId?: string;
                   originUpdateId?: number; suggestedReply?: boolean },
         signal?: AbortSignal): Promise<Note>;
findChats(params: { email?: string; phone?: string },   // exactly one
          signal?: AbortSignal): Promise<Chat[]>;       // at most 20: id, type, surface
```

`action` is the literal `"typing"` and not a string: Telegram's vocabulary is
valid in Telegram and `400 ACTION_NOT_SUPPORTED` here. Having the compiler say so
before the server does is free.

### 7.3 Runtime — what most people will use

```ts
const bot = createBot({
  token: process.env.CHASKY_BOT_TOKEN!,
  baseUrl: process.env.CHASKY_API,          // default: production
  transport: polling({ limit: 50, timeoutSeconds: 25 }),  // the only one today (§11); timeoutSeconds defaults to 25 if omitted
});

bot.command("start", ctx => ctx.reply("Hi, I'm pepi."));
bot.on("text",       ctx => ctx.reply(`You said: ${ctx.message.text}`));

bot.onError(err => logger.error(err));       // already redacted (§10.3)
bot.onFatal(err => process.exit(1));         // 401/403/409 from the poll: the bot does not continue (a paused org is not one, §10.2)

await bot.start();
await bot.stop();                            // cuts the in-flight long poll
```

`ctx` carries the update, the message, the `chatId`, the raw client, and the
shortcuts `reply` (a `sendMessage` to the update's chat, with a managed
`Idempotency-Key`) and `typing`.

**The runtime never sends `sendChatAction` on its own.** Typing is a product
decision — whether it helps depends on how long the bot takes to answer — so the
author calls `ctx.typing()` when they want it. Sending it automatically would
double every bot's request count, including bots that answer in five milliseconds
where the indicator is just flicker. pepibot sends it before every reply; that is
a choice its author made, not a behaviour to inherit.

**A domain detail the SDK must reflect:** a bot **cannot start** a conversation.
It can only reply in a chat it already knows, because the conversation is created
by the human opener (`POST /bots/{botID}/conversation`). The `chatId` is learned
from updates. A method suggesting "send this user a message" would be an API lie;
if the SDK exposes sending outside a handler, it must ask for a `chatId` the
author stored themselves.

---

## 8. Semantics: what the SDK guarantees and what it delegates

This is the section that makes the SDK more than a `fetch` wrapper, and the one
to read in full before writing a bot.

### 8.1 Guarantees

- **G1 — One in-flight poll per instance.** Calling `start()` on an
  already-started instance is an immediate local error, not a bot receiving half
  its messages.
- **G2 — The offset always advances.** It is computed as `max(update_id) + 1`
  over the **received** batch and sent on the next poll regardless of what
  happened to the handlers: exception, timeout, rejection, already-seen update.
  Advancing belongs to the transport, not to the business logic.
- **G3 — Deduplication by `update_id`, using a threshold.** Everything with
  `update_id <= lastSeen` is discarded, and `lastSeen` is **a single integer**:
  no data structure is needed. The server delivers in strictly ascending order
  and never emits regressive identifiers, so an `update_id` below the threshold
  is **always** a duplicate (D6, §12 — verified against the code). pepibot uses a
  `map` that grows forever; in a process that lives for months that is a leak,
  and the threshold removes it at the root.

  That integer is **the same one** that feeds the offset: `offset == lastSeen + 1`
  at all times (D7, §12). The SDK stores one number, not two.
- **G4 — Managed `Idempotency-Key`.** A fresh key per logical message, the
  **same** one on every internal retry of that send. The author never writes it
  or sees it. If the randomness source fails, **nothing is sent**: sending
  without a key is worse than not sending, because a retry would create a
  duplicate.

  A note has no such key on the server (`sendNote`), so a second request is a
  second note. The SDK therefore **never resends a note**: a transient failure
  is returned as it is, in the raw call and in the `note` shortcut. The key of a
  Maildesk reply is made per logical message, so `409
  MAILDESK_REPLY_IDEMPOTENCY_CONFLICT` (the same key with another text) cannot
  come from the SDK's own sends. (`g4`, two cases)
- **G5 — Token redaction on every error leaving the SDK.** Including transport
  errors, and recursively through `cause`, `stack` and any field carrying a URL.
  A smith's token has no `bot` prefix in the path, and is redacted all the same.
  (`g5`, two cases)
- **G6 — Clamping `limit` and `timeout`.** A reasonable `timeout: 60` must not
  turn into a `400`; it is clamped to the server's maximum and a warning is
  emitted. The runtime's polling transport also **defaults an unset timeout to
  25 seconds** (the raw `getUpdates` keeps the server's default of `0`): an unset
  value would otherwise be forwarded as `0`, the server would answer at once and
  the loop would short-poll in a tight loop. In TypeScript and Python `undefined`
  / `None` is "unset" and an explicit `0` is honoured; Go's `int` cannot tell the
  two apart, so there `0` means "use the default" and short polling is only
  available through `Client.GetUpdates`. The SDK's own HTTP client allows more
  than the 30 s maximum (+15 s) so an idle poll is never a transport error; a
  custom HTTP client must do the same. Values the server rejects outright —
  negatives, `limit: 0` — are rejected in the SDK, with the reason, before spending a request.
- **G7 — Backoff retry on the transient, a hard stop on the terminal.** `401`,
  `403 BOT_SUSPENDED` and **`409 CONFLICT_POLLING`** stop the bot and fire
  `onFatal`: retrying a revoked token is infinite noise, and retrying a `409` is
  an **eviction war** where two instances displace each other and neither
  processes anything (§3.1). Network errors, `5xx` and timeouts retry with
  exponential backoff and jitter. **One `403` from the poll is not terminal:**
  `SMITHS_DISABLED` means an administrator paused BotSmith for the
  organization, so the bot keeps polling every `pausedRetry` (30 seconds by
  default), reports the pause once, and resumes by itself (§10.2). Every other
  `401`, `403` and `409` from the poll is terminal, as stated.
- **G8 — Clean cancellation.** `stop()` aborts the in-flight long poll; it does
  not wait up to 30 seconds for the server's deadline to expire.
- **G9 — Identifiers are re-emitted exactly as received.** The SDK never converts
  an id (§9). The same holds for `from.username`, the handle an organization
  bot reads: passed through as it arrived, and absent when the server sent
  none, never `""`. A smith's chat id (`<surface>:<type>:<id>`) is an id like
  any other: re-emitted as it arrived, never parsed, built or validated by the
  SDK, and a raw id answers `400 CHAT_ID_INVALID`. `origin_update_id` is the
  other id a smith's send can carry: sent exactly as the author gave it, only
  when given, never copied from the event. The one field the shortcuts do fill in is the
  inbox id of an `inbox:conv:` chat (`400 INBOX_ID_REQUIRED` without it), taken
  from the message's own `inbox_id` only when its `surface` and `type` say it is
  an inbox conversation, and never when the author named one; the chat id is not
  read for it. `inbox_id`, `lang`, `suggested_reply` and `email`/`phone` travel
  only when given. `findChats` refuses both or neither of `email` and `phone`
  before any request. (`g9`)
- **G10 — What the SDK does not know still reaches the author.** An unknown
  `chat.type`, an unknown update kind or an unknown field is passed through,
  never rejected, dropped or turned into an error: the server adds them without
  waiting for bots to update (group chats, `my_chat_member`, and files next).
  A smith's `chat.surface`, its `thread`, `conversation` and `ticket` chat types
  and its `inbox_id`, `is_note`, `has_attachments` and `from.email` fields are
  in that group: they arrive when sent, are absent when not, and are never
  filled in. A message that only says `has_attachments` (empty `text`, no
  `attachments`) has no file to give the attachment handler, so it goes to the
  text handler.
  Every update reaches the author's catch-all handler, with its raw form for the
  kinds the SDK has no type for. (`g10`)
- **G11 — A `429` is an instruction to wait, never a stop.** The SDK waits at
  least `parameters.retry_after` seconds, then resends the same message with the
  **same** `Idempotency-Key` (G4); a `429` while polling waits and keeps polling.
  It is not one of the poller's terminal codes. (`g11` pair) The same holds for `findChats`: `429
  SMITH_FIND_CHATS_RATE_LIMITED` (30 a minute per bot) waits its `retry_after`
  and the search is sent again, since it only reads. (`g11`)
- **G12 — Mentions travel verbatim.** The `user_id` of each mention reaches the
  author as the string that arrived, and a send carries `mentions` only when the
  author gave some; never an empty or `null` field. (`g12`)
- **G13 — A command runs only when it is addressed to this bot.** `/word` and
  `/word@<this bot's username>` run the command registered as `word`; the
  username compares case-insensitively, with a leading `@` ignored, and may
  contain `-`. `/word@another_bot` and `/word@` are not commands for this bot
  and reach the text handler as plain text. This is the server's own rule for
  what counts as a command in read mode `mentions`, so the bot and the server
  never disagree about it. The username comes from `getMe`, asked once, the
  first time a suffixed command needs it. (`g13`)
- **G14 — An attachment reaches the attachment handler whole.** A message that
  carries attachments arrives with an empty `text`, what was written in
  `caption`, at most 10 `attachments` and `attachments_truncated` when there
  were more. It goes to the attachment handler, never to the text or command
  handlers, which would see an empty string. Every field of every attachment
  arrives, `file_id` as the string it was (G9) and `kind` as free text (G10).
  The download helper fetches `url` exactly as received, streamed and without
  the bot token: it points at the media store, may be signed, and expires
  within hours. There is no `getFile`. (`g14` pair)
- **G15 — A document is streamed, sized, and retried as one message.**
  `sendDocument` sends `multipart/form-data` with a `Content-Length`, reading
  the file as a stream, never whole into memory. A file over 100 MB, or empty,
  is refused locally before any request (A17). A transient failure resends the
  whole file, read again from its start, with the **same** `Idempotency-Key`
  (G4); a `413` is a business error of that send and is never resent. (`g15`
  trio)
- **G16 — The history iterator neither repeats nor skips.** `getChatHistory`
  pages newest first; the iterator sends, as `before_message_id`, the
  `message_id` of the last message of the page before, exactly as it arrived
  (G9). Only `has_more: false` ends the walk: a page shorter than the limit is
  not the end, because the server can drop a message after counting the page
  (an attachment message whose files are gone, a document it cannot project). A `limit` over 100 is clamped with a warning, one under 1 is
  refused locally (G6). If the server ever answers an empty page with
  `has_more: true`, there is no cursor to continue from: the iterator warns
  and stops instead of asking the same question forever. (`g16`)
- **G17 — A reaction travels as its code-point key, never as the emoji.** The
  SDK converts an emoji to the key the server stores (`0x` and upper-case hex
  without padding, one per code point, joined by one space: `👍🏽` is
  `0x1F44D 0x1F3FD`), walking code points and never UTF-16 units. A canonical
  key passes through unchanged; anything else that starts with `0x` is refused
  rather than read as text. Whatever the server would answer `400
  INVALID_CODE_POINT` (more than 16 code points, a control or bidirectional
  character, a lone surrogate) is refused locally with a usage error naming
  that code, before any request. `""` removes the bot's reaction. The call is
  idempotent, so the runtime's shortcut retries it like any transient
  failure. (`g17` pair)

  **A smith takes the other form.** An organization bot's server validates a
  real emoji and rejects a `0x…` key, so with a `bsmt1_` token the same
  validation runs first and the call then sends the emoji: what the author wrote,
  or the one a canonical key names, code point by code point. `""` still removes
  the reaction. (`g17`, three cases)
- **G18 — Inline keyboards travel in Telegram's names, and a tap is answered
  once.** A keyboard leaves as `reply_markup: {"inline_keyboard": [[...]]}`
  with `callback_data` and `url`, never the SDK's own field names, and each
  button carries only the one of the two it uses: never an empty or `null`
  other (M1). `sendDocument` carries it as a text field holding that JSON
  object, as with `mentions`. A keyboard the server would answer 400 to is
  refused locally, before any request, with a usage error naming the server's
  code: `REPLY_MARKUP_INVALID` for the shape (1 to 10 rows, 1 to 8 buttons a
  row, 50 in all, 1 to 64 characters of text after trimming spaces, exactly
  one of `callback_data` and `url`), `CALLBACK_DATA_TOO_LONG` for data over 64
  **bytes**, `BUTTON_URL_INVALID` for a url that is not absolute `https` with
  a host and no credentials, up to 2048 bytes. A tap arrives as an update with
  `callback_query` and no `message`, and reaches the callback handler with its
  `data`, `from` and the `message` tapped, `reply_markup` included; the text
  and command handlers never see it. The runtime never answers a tap on its
  own: the author answers it once with `answerCallbackQuery`. A second answer
  is `400 CALLBACK_QUERY_ALREADY_ANSWERED`, a business error of that tap that
  is reported and never retried; a transient failure of the answer is
  retried like any other. The author edits a message of the bot with
  `editMessageText` (`chat_id`, `message_id`, `text`, `reply_markup`) or, to
  change only the buttons, `editMessageReplyMarkup` (`chat_id`, `message_id`,
  `reply_markup`), which leaves the text alone and does not mark the message
  as edited. In both, as in Telegram, an edit **without** `reply_markup`
  removes the keyboard: the field is left out, never sent as a `null` or an
  empty keyboard, which the server refuses. The text and the keyboard are
  checked locally with the rules of `sendMessage`. An edit that changes
  nothing is `400 MESSAGE_NOT_CHANGED`, and a text edit of a message with
  attachments is `400 MESSAGE_CANT_BE_EDITED`: business errors of that edit,
  reported and never retried. A transient failure of an edit is retried like
  any other, so a `MESSAGE_NOT_CHANGED` right after one can mean the first
  attempt landed. (`g18`, eight cases)
- **G19 — The command menu travels in Telegram's names, and a list the
  server would refuse costs no request.** `setMyCommands` sends `commands`, a
  list of `{command, description}` in the order people see it, and replaces
  the menu before it; `getMyCommands` reads it back in that order, an absent
  or malformed result being an empty menu; `deleteMyCommands` clears it. The
  three also take `scope` and `language_code`, which the server reserves:
  only `{"type": "default"}` and an empty language are accepted today, and
  the SDK refuses anything else locally with `SCOPE_NOT_SUPPORTED` or
  `LANGUAGE_CODE_NOT_SUPPORTED` instead of dropping it, so the bot never
  believes it declared a per-language list when it replaced the general one.
  Unset, they are left out, never sent as `null` (M1). `commands` is always
  sent, also when empty: `[]` clears the menu, while an absent list is a 400.
  A list is refused before any request, in the server's order and with its
  code: `COMMANDS_INVALID` for more than 100 commands, a description that has
  a control character or is not 1 to 256 characters (code points, after
  trimming spaces), or more than 32 768 bytes of names and trimmed
  descriptions in all; `COMMAND_NAME_INVALID` for a name outside
  `^[a-z0-9_]{1,32}$`, which is refused and never normalised; and
  `COMMAND_DUPLICATED`. A `400` from these methods is a business error,
  reported and never retried. A transient failure, a `429` from the menu's
  own quota included, is retried by the runtime's methods, waiting
  `retry_after`: the call replaces the whole list, so resending it is always
  safe. The menu only helps people type: a chosen command reaches the bot as
  a plain text message, and the list is not derived from the handlers
  registered with `command()`. (`g19`, seven cases)
- **G20 — Bot to bot is delivered whole and refused by code.** In a group
  that turned bot to bot on and paired the bots, an update another bot wrote
  arrives with `from.is_bot: true`, the bots it mentions in `mentions` with
  their `bot:` ids, and `reply_to_message` from a bot; the SDK hands it to
  the handler whole and never filters it as a loop guard, because the guard
  is the server's brake. Its three refusals need no new rule: `403
  BOT_TO_BOT_NOT_ALLOWED` and `403 BOT_TO_BOT_PAUSED` (5 bot-to-bot messages
  since a person wrote, no `retry_after`) are business errors of that send,
  reported and never retried, and the bot lives on; `503
  BOT_TO_BOT_UNAVAILABLE` (the brake fails closed) is transient and resent
  with the **same** `Idempotency-Key` (G4). (`g20`, three cases)

  The same holds for a smith's refusals, which are all business errors, by
  code, reported and never retried, and none stops the bot: `403
  SMITH_LOOP_PAUSED` (five smith messages in a row in a chat where no member
  wrote; a member writing releases it, and so do 24 hours; no `retry_after`),
  `403 SMITH_CAPABILITY_NOT_GRANTED`, `403 SMITHS_DISABLED`, `403
  SMITHS_NOT_AVAILABLE`, `403 SMITHS_EXTERNAL_DISABLED`, `403 SMITH_ARCHIVED`,
  `400 CHAT_ID_INVALID`, `400 METHOD_NOT_SUPPORTED_ON_SURFACE`, `400
  METHOD_NOT_SUPPORTED_FOR_SMITH`, `400 INBOX_ID_REQUIRED`
  and `409 MAILDESK_REPLY_IDEMPOTENCY_CONFLICT`. (`g20`, one case; `g4`, one
  case for the last)

- **G21 — An audio list is asked for by message, and filling it is never
  doubled.** `createAudioList` takes `message_id` and `name`, and nothing that
  names a person or a chat: the server takes the owner from the message, which
  has to be one a person addressed to the bot in the last 24 hours. The same
  message answers the same list, so the runtime's shortcut retries the
  transient. `addAudioToList` is `multipart/form-data` (`list_id`, `title`,
  `duration` in whole seconds, the file under `audio`), streamed with its
  length like a document, up to 25 MB and refused locally above that or when
  empty. Its shortcuts send one `Idempotency-Key` per audio, the same on every
  retry (G4). `403 AUDIO_LIST_SHARED`, like every other refusal, is reported
  and never resent, and the bot lives on. (`g21`, two cases)

#### Administration (M1–M6)

These existed only as labels inside the conformance cases until 2026-09-11. Each
names the cases that verify it.

- **M1 — An unset optional field is omitted, never sent as `null`.** The server's
  decoder rejects a `null` even where the field is optional. (`m1`, `m9`)
- **M2 — An administration error keeps its meaning.** `409 STALE_STATE` is
  retryable after re-reading, the opposite of the runtime's `409`; quota and rate
  limits are not a loss of access, and neither is a `403 WEBHOOK_KEY_MISMATCH`:
  errors are classified by the envelope's code, not the status. (`m2`, `m3`,
  `m11`)
- **M3 — A revealed credential reaches the caller once and stays nowhere else.**
  A bot token in `data.secret` or a developer key in `data.developerKey` comes
  back from the call itself, and never through an error, a warning or the
  client's own representation. A decoder that lacks the field fails this too.
  (`m4`, `m7`)
- **M4 — `createBot` drives the whole dialogue and cleans up after itself.** Four
  chained steps with revision chaining, and a `/cancel` when it fails half way.
  (`m5`, `m6`)
- **M5 — A listing reaches the caller with its values intact.** Asserted on
  values, never field names, which are idiomatic per language. (`m8`)
- **M6 — A failure that still changed something says what it changed.** A
  `rebind` answered `409 WEBHOOK_KEY_REVOKED` has already moved webhooks onto a
  key that is now revoked; the moved bots reach the caller with the error.
  (`m10`)

### 8.2 Delegated — explicitly, and worth reading

- **L1 — Exactly-once does not exist.** The server does not promise it and the
  SDK cannot invent it. If a handler has outward effects — charging, sending
  mail, opening a ticket — the idempotency of **that** effect is the author's.
  G3 reduces duplicates; it does not eliminate them.
- **L2 — Offset persistence across restarts.** By default the offset lives in
  memory: on restart the server redelivers the PEL and the bot sees already
  processed updates again. An optional `OffsetStore` hook is exposed — `load()` /
  `save(n)`, invoked once per batch — and **the default's reprocessing is
  documented** (D7, §12).
- **L3 — One process per bot.** G1 holds **per instance**: the SDK cannot see
  another replica. **Since 2026-09-08 the server does reject it** with a `409`
  (§3.1), so this stopped being the system's worst failure mode — it was silent,
  now it is loud — and became a normal operational condition.

  What stays delegated is **deciding how many processes run**. The server leaves
  the most recently started one polling; if the deployment brings up two
  replicas, one will die with a `409` every time. The SDK reports the fact;
  keeping it to one is the deployment's job.
- **L4 — Stream retention.** `BOTAPI_STREAM_MAXLEN=10000` per bot, and `XTRIM`
  can take unacknowledged updates with it. A bot down for longer than that window
  loses updates. That is operations, not SDK.
- **L5 — Meaning.** What to reply, when, and with what text.

---

## 9. Identifiers

**One rule: in Chasky every identifier is a `string`, and the SDK never converts
them.** It receives strings, stores strings, re-emits strings.

Observed against a live server on 2026-09-09, and worth reproducing exactly
because the shape is not what a careful reading of the server spec suggests:

```
chat.id     bot:bot:1a140818-…-5a3e27885501:3a532be3-…-9fd9424fd5bc
from.id     3a532be3-…-9fd9424fd5bc          (the human: a bare uuid)
message_id  botmsg:0a621ee28afcb8f6…
```

**`chat.id` carries `bot:` twice.** The server spec says the conversation id is
`bot:{botID}:{userID}` and, separately, that `Bot.ID` is `bot:{uuid}` — so the
prefix appears once from the conversation and once from inside the botID. Both
statements are correct; substituting them is what surprises.

All three SDKs were run against a live server on 2026-09-09 and printed the same
shape, so the mapping is verified three times over rather than assumed once.

**That is observable structure, not contract**, and this is the case that proves
why the distinction matters. The SDK never parsed these ids, so the double prefix
cost it nothing — it round-tripped the string and the bot worked on the first
try. An SDK that had "understood" the format well enough to split out the botID
would have broken here, silently, on a real server. The server holds the same
rule for itself: it does not parse ids to authorise. **An id is an opaque
label.**

**`flexID` is not ported.** pepibot's type, which remembers whether an id arrived
as a string or a number, solves a problem that only exists when one binary talks
to both Chasky and Telegram. In a Chasky-native SDK that problem does not exist,
and copying it would drag a solution in without its problem: it adds a custom
type where `string` suffices, and asks the author to think about an ambiguity
their platform does not have.

**`update_id` is the one numeric exception**, and it deserves its paragraph. It
is an `int64` server-side (`INCR botapi:seq:{botID}`, one per bot, starting at
zero). In JS integers are exact up to 2^53; a real `int64` does not fit. In
practice a per-bot counter comes nowhere near that ceiling, so it is represented
as a `number`. **This is written down so nobody "fixes" it to `BigInt` without
knowing why, and so that if the server ever changes the sequence generator — to a
snowflake, to a timestamp — this decision is reopened.** Gaps in the sequence are
valid and expected; the SDK must not treat them as loss.

---

## 10. Errors and redaction

### 10.1 Types

```ts
class ChaskyApiError extends Error {
  readonly code: number;         // 400, 401, 403, 404, 409, 500 — flow control
  readonly description: string;  // server string — logs ONLY
  readonly method: string;       // "sendMessage", ...
}
class ChaskyTransportError extends Error { readonly cause: unknown }
```

Flow control goes **through `code`**, never through `description`: the server
declares the description readable and stable, but not enumerated.

**One narrow exception, and the only place the SDK reads `description`:** a
`403` **from the poll** whose description is `SMITHS_DISABLED` (§10.2, class
*Paused*). The server declares this value a stable code with pause semantics
("the organization is inactive or has BotSmith turned off; the token works again
when it is turned on"), and the alternative is worse than reading one string: a
terminal stop on an administrator's pause leaves the bot dead with nothing to
restart it. The exception is exact-match on that one value, from that one call;
every other description, and the same description from a single call, keeps the
rule above.

### 10.2 Classification

**Classification is by code *and by which call produced it*, never by
`description`.** An earlier draft of this table split `403` into
`BOT_SUSPENDED` (terminal) and `CHAT_FORBIDDEN` (business), which contradicted
§10.1: the server does not declare `description` enumerated, so flow control
must not read it. The **method** resolves it without touching the string, and
more robustly.

| Class | Codes | What the SDK does |
|---|---|---|
| Terminal | `401`, `403`, `409` — **from the poll**, except the Paused case below | Stops the bot, fires `onFatal`. No retry. A `409 CONFLICT_POLLING` retried is an eviction war (§3.1), and the message says "another instance took over polling", not "configuration error". |
| Paused | `403` **from the poll** whose description is `SMITHS_DISABLED` (the one description the SDK reads, §10.1) | Does **not** stop the bot. Keeps polling every `pausedRetry` (default 30 seconds; the wait ends at once on `stop()`, G8). It reports the error through `onError` **once**, on entering the pause, and not on every poll while it lasts; after a successful poll the pause is over, and a later `SMITHS_DISABLED` reports again. |
| Business | `400`, `403`, `404` — **from a single call** | Returns the error to the caller. No retry: retrying an empty `text` yields an empty `text`. |
| Transient | `500`, `5xx`, network, timeout | Exponential backoff with jitter, **reusing the same `Idempotency-Key`**. |
| Rate-limited | `429 TOO_MANY_REQUESTS` — **from any call, the poll included** | Transient: waits at least `parameters.retry_after` seconds (longer if the backoff is longer), then retries with the same key (G11). |

The reasoning: a `403` while **polling** means this bot is barred from polling at
all — terminal, unless the server says it is only paused (`SMITHS_DISABLED`). A `403` from a **send** means that one chat is not ours — the bot
lives on. Same shape for `401`. Reading the method is both correct and immune to
a description the server never promised to keep enumerated.

### 10.3 Redaction — mandatory, not optional

**No object the SDK exposes may contain the token.** The rule is not "be careful
when logging": the token travels in the path and the transport embeds the URL in
its own errors, so the `Error` is born contaminated before anyone touches it.

Implementing the rule:

1. Every error crossing the SDK boundary passes through a redactor that replaces
   the token with `<REDACTED>` in `message`, `stack`, and recursively in `cause`.
2. Both the **token** and the path patterns `/bot<anything>/` and
   `/bsmt1_<anything>/` (a smith's segment has no `bot` prefix) are redacted, to
   cover a token other than the configured one.
3. The SDK **does not log on its own**. It emits events; logging is the author's
   call. But everything it emits is already redacted, so the author's decision
   cannot leak the credential.
4. The token never appears in the client's representation: `toString`, `inspect`,
   serialisation.

**Administration credentials follow the same rule.** A developer key never
appears in the admin client's representation, and revealed values — a bot token
(`SecretReveal`) or a developer key (`DeveloperKeyReveal`) — print a redacted
placeholder wherever the language has a representation hook: `String`/`GoString`
in Go, `__repr__` in Python. The value is still reachable from the returned
field, which is the one place it has to be (M3).

**And one more rule pepibot does not cover:** if `baseUrl` is `http://` and the
host is not loopback, the SDK **warns once at construction** (D8) — a token in
the path over plaintext is written into every proxy along the way. Over HTTPS the
path is encrypted; over HTTP it is not. "Loopback" means `localhost`,
`127.0.0.0/8`, `::1` and `*.localhost`, and deliberately not `*.local`. Silence
it explicitly with `allowInsecureTransport: true`.

---

## 11. Webhook

**Corrected 2026-09-10.** Every earlier version of this section said Chasky had
no outbound webhook delivery. **It has.** Deltas 12, 18, 19 and 20 in the server
repo specify, design, implement and gate it, and the runtime has a fifth method:

```
POST <base>/bot<TOKEN>/getWebhookInfo   ->  WebhookInfo
```

```
WebhookInfo {
  url, has_secret_token, pending_update_count,
  last_error_date?, last_error_message?, state?, developer_key_preview?
}
```

Three details the server is explicit about, and the SDK repeats rather than
smooths over:

- **`has_secret_token` answers "is one configured", never "which one".**
- **`last_error_*` describe the LAST RUN of failures, not all time**: a
  successful delivery clears them. An error from three days ago next to a
  working webhook would confuse more than it explains.
- **An empty `state` means the bot has no destination registered and is still
  polling.** `active` and `suspended` are the webhook states.
- **`developer_key_preview` is the preview of the key the webhook was registered
  with** (server delta 26), never the key or its hash. Revoking that key
  suspends the webhook; see §2.3 for how to rotate it without a gap.

What this section got right, and why it cost nothing to be wrong: **D4 kept the
webhook as a transport seam with no commitment to its shape.** So there is
nothing to unpick — only something to add. Had the SDK invented a webhook API
back then, it would be wrong now in a way that shipped.

### Reconciliation of 2026-09-10, and what it did not cover

Deltas 15 to 20 in the server repo were read after discovering this SDK had been
written against a branch 48 commits behind. Of those:

- **15 (exact search and visibility)** changed behaviour the contract describes:
  both points in §2.2, and **new bots now default to private**, which is noted on
  every `createBot` facade.
- **16 and 17** are closure reports — test runs and turning on the pilot gates.
  They change no contract.
- **12, 18, 19, 20** are the webhook, corrected in this section.

Checking the branch distance first would have saved the detour:

```bash
git rev-list --left-right --count HEAD...<branch>
```

### How the SDK was wrong about this at all

Nineteen conformance cases were green while the contract declared a whole
surface nonexistent, because every one of them answers against this SDK's own
fake. The live smokes did not catch it either: they exercise the four methods
the contract knew about. **A test can only contradict an assumption it was told
to make.**

**What is still true, and is what D4 bought:** the transport is a parameter, and
the author's handlers do not change when it changes.

```ts
createBot({ token, transport: polling({ ... }) })    // today
createBot({ token, transport: webhook({ ... }) })    // once it exists
```

That is the whole promise: `bot.on("text", ...)` survives the switch.

**What is known now, because the server delivers webhooks:** a delivery is an
HTTPS `POST` whose body is **one update, as JSON, in exactly the shape of one
element of `getUpdates`' `result`** (the same wire struct: `message.date` is
Unix seconds as a number), and the secret travels in the header
`X-Chasky-Bot-Api-Secret-Token`. The SDK offers the two pieces an author's own
HTTP handler needs, and nothing more:

| | Go | TypeScript | Python |
|---|---|---|---|
| The header name | `WebhookSecretHeader` | `WEBHOOK_SECRET_HEADER` | `WEBHOOK_SECRET_HEADER` |
| Read a body into the same `Update` the poll hands a handler (`raw` kept) | `ParseUpdate(body)` | `parseUpdate(body)` | `parse_update(body)` |
| Check the secret, in constant time; false when the secret or the header is empty | `VerifyWebhookSecret(h, secret)` | `verifyWebhookSecret(headers, secret)` | `verify_webhook_secret(headers, secret)` |

Decoding the body straight into the public `Update` fails because its `date` is
a time and the wire's is a number; `parseUpdate` is the same mapping the poll
uses.

**What is NOT committed:** a `webhook()` transport, an HTTP handler or server
inside the SDK, and the server's retry model (how many times, and how fast, it
redelivers). None of it is known, and committing to it today would be inventing
the server's contract from the client.

**Three things the SDK does know already**, because they are decided server-side:

- **Polling and webhook are mutually exclusive.** This is not copied Telegram
  style: both would consume from the same consumer group and compete, with the
  same invisible symptom as §3.1. Configuring both transports must be an SDK
  construction error, not something discovered in production.
- **The URL is registered through BotSmith, not through the token.** There will
  be no `setWebhook` on the token surface, deliberately: a leaked token today
  lets someone send messages as the bot — bad, bounded, closed by rotating; if it
  also allowed registering a webhook, the attacker would redirect **all inbound
  traffic** to their own server and read conversations without the owner
  noticing. When it exists, webhook configuration lives in the **management**
  subpath, not in the runtime entrypoint.
- When a bot is in webhook mode, `getUpdates` answers with an **explicit error**,
  not an empty list. The SDK must translate that error into a message saying "you
  are asking on the wrong channel", because an empty list reads as "no messages"
  and is the worst possible confusion.

---

## 12. Decisions

All fourteen are closed. They are applied, not re-litigated, unless new evidence
shows up — and when it does, the record says what the old reasoning was so the
change is deliberate.

| # | Decision | Resolution | Rationale |
|---|---|---|---|
| **D1** | Languages and order | **TS → Go → Python**, all three | The second port is what validates conformance; Go is the cheapest second. §5 |
| **D2** | Telegram-compatible or native? | **Native**, with Telegram's mental model | Ids are string vs number; every coercion is a silent error. §4 |
| **D3** | Surface | **Two separate surfaces**; runtime first, management later | Incompatible envelopes and a `409` that means the opposite on each. *How* they are packaged is fixed by **D14**; separation is held by requirements R-A to R-D in §6 |
| **D4** | Webhook | **Transport seam, no commitment to shape** | The server has not built it yet. §11 |
| **D5** | pepibot's fate | **Conformance client**, kept outside the repository and not the seed of `go/` | It is the only client running against both platforms, and a native SDK loses that. It lived in `reference/pepibot/` until 2026-09-11, when examples were taken out of the library |
| **D6** | Deduplication by `update_id` | **Threshold `> lastSeen`**: one integer, no data structure | Verified against the code (below). Cheaper **and** more correct than a finite window |
| **D7** | Offset persistence | **Optional** `OffsetStore` hook, in-memory default | A disk default surprises; an in-memory one reprocesses **visibly**. And the state is **a single integer** (below) |
| **D8** | Non-loopback `http://` | **Warn once**, do not refuse; explicit opt-out | Refusing breaks legitimate internal staging — TLS terminated at the ingress, tunnels, compose |
| **D9** | Layout and names | **Monorepo `botsmith-sdk`** —BotSmith names the **whole bot product**, not just the manager— one directory per language at the root; npm scope **`@chasky/`** confirmed available | Three ports of one contract, same team, same time. Detail in `01-organization.md` |
| **D10** | Conformance format | **JSON cases** + one HTTP fake per language | Idiomatic and process-free. **Reversible** (below) |
| **D11** | Versioning | **Independent per artifact** (per language until D14) + contract version declared separately | Each artifact has its own semver (D14): a packaging fix in Python does not force empty releases in TS and Go, and an admin change does not force a runtime release. The question that matters —do they guarantee the same?— is answered by the contract version |
| **D12** | Translate `docs/` to English | **Done on 2026-09-09.** Included renaming `01-organizacion.md` → `01-organization.md`, updating links, and dropping the *"(in Spanish for now)"* notices | It was tracked as a numbered decision rather than a loose TODO precisely so it would be counted among what was pending instead of evaporating |
| **D13** | Packaging of the two surfaces | **Superseded by D14.** Was: one artifact per language, two entrypoints, `@chasky/botsmith` and `@chasky/botsmith/management` | Was: the artifact is named after the product (D9) and the three ecosystems come out symmetric. The implementation split administration off anyway, because its credential was the platform's own secret |
| **D14** | Packaging once developer keys exist (2026-09-11) | **Separate packages in npm and PyPI** —`@chasky/botsmith-sdk` and `@chasky/botsmith-sdk-admin`; `chasky-botsmith-sdk` and `chasky-botsmith-sdk-admin`— **and a subpackage in Go** (`go/admin`). Named before the first npm or PyPI release | Developer keys (server delta 22) removed the credential reason for the split, as `02-developer-api.md` anticipated. Kept apart for cadence: administration follows the server's deltas and the runtime does not. Supersedes D13; requirements R-A to R-D in §6 still hold |

### D6 verification (2026-09-08)

Read in `internal/core/botapi/infrastructure/redis/`, branch
`cc-jose-nieto/botapi`:

1. **`producer.go`** — the Lua script's `XADD` uses an **explicit stream ID**
   equal to `<update_id>-0`, so **stream order is `update_id` order**. The script
   also compares against the stream's last ID and aborts rather than emit a
   regressive one: there are **valid gaps, never backwards ids**.
2. **`updates.go`** — the reader walks the **PEL** first (`XREADGROUP` from
   `"0"`, cursor advancing by `entry.ID`) and only then the **new** entries
   (`">"`), which by construction have ids greater than any pending one.

From that: **every response arrives in strictly ascending order**, and so does
the sequence across responses as long as the offset advances (G2). The only
source of repetition is a PEL redelivery, and it always carries
`update_id <= lastSeen`.

**The threshold does not over-filter**: with no regressive identifiers, an
`update_id` below the threshold is always a duplicate.

**And it is more correct than a finite window.** If the consumer group is
recreated — the reader's own `NOGROUP` path — the last-delivered-id resets to
zero and **the entire stream** is redelivered. A window of N=1000 reprocesses
everything older than those thousand entries; the threshold does not flinch. It
is chosen for correctness; being one integer instead of a structure is the bonus.

*Scope*: the threshold holds **within the process's lifetime**. On restart
`lastSeen` starts at zero and the PEL is reprocessed — that is **D7**, not D6,
and it is the default documented in L2.

### D7 — and the finding that the state is a single integer

`OffsetStore` is a two-method interface, `load()` and `save(n)`, invoked **once
per batch** and not per update: saving per update would be correct and slow.

And there is a simplification falling out of D6 that is worth writing down before
implementing it three times: **the offset and the dedup threshold are the same
number.**

Under G2 the offset is `max(update_id in batch) + 1`, and under G3 the threshold
is `max(update_id processed)`. Since the offset advances regardless of what
happens to the handlers, `offset == lastSeen + 1` holds at the close of every
batch. **They are not two pieces of state: they are one.** The `OffsetStore`
persists one integer, and both fall out of it.

The default is in-memory because a disk default surprises — where does it write,
with what permissions, what happens in an ephemeral container? — and because
reprocessing on restart violates nothing: at-least-once is already delegated in
L1. It is visible, it is documented, and whoever does not want it implements the
interface.

### D10 — JSON cases, and why not the single binary

The alternative was a conformance binary hosting the fake, with all three SDKs
hitting it over real HTTP. It is **more faithful** — real HTTP, not a mock — and
it is paid for dearly: it has to be built and maintained, every CI has to start
it, wait for the port and kill it, and a whole family of new failures appears
that are not the SDK's (occupied ports, startup races).

JSON cases with a per-language fake use the HTTP mock each ecosystem already has,
with no external process. **JSON and not YAML** because all three languages parse
it without adding a dependency.

The real risk is three fakes interpreting a case differently. It is bounded by
having the case declare **the expected requests exactly** — method, path,
headers, body — and having the fake merely replay them: what is verified is the
observed against the declared, never logic living inside the fake.

It is a **reversible** decision, and that is half the argument: if the three
fakes start diverging, migrate to the single binary with the same cases.

### D11 — package version and contract version

Each artifact carries its own semver (D14): a packaging fix in Python does not
force empty releases in TypeScript and Go, and a change to the admin surface does
not force a release of the runtime bot authors depend on.

Separately, each artifact declares **which contract version** it satisfies, and
conformance cases declare which version they belong to. That answers the one
question that actually matters across three implementations: *do these two SDKs
guarantee the same thing?* — which the package version does not.

The contract version is `MAJOR.MINOR`: **MINOR** when a guarantee is added,
**MAJOR** when an existing one changes.

---

## 13. What we ask of the server

These come out of this analysis and are `backend-api-go` tickets, not SDK work.

- **S1 — `409` on concurrent `getUpdates`, like Telegram. ✅ RESOLVED
  (2026-09-08, commit `d4526381`).** This was finding #1: two consumers split the
  updates with no visible error, and no amount of client discipline could detect
  it from outside. Today there is a per-bot lock and a `409 CONFLICT_POLLING`
  (§3.1). The system's worst failure mode — silent, intermittent, impossible to
  diagnose — became an error message.

  **A caveat for the server repo, not for the SDK:** `Req.X1` in
  `14-poll-exclusion.md` says the *arriving* poll fails; the implementation does
  the opposite and **evicts the incumbent**, for the reason given in the commit.
  The code wins and the SDK is written against the code; that spec is stale.
- **S2 — Normalise `getMe`.** It returns `first_name` (a Telegram name) where the
  rest of the contract uses `name` (a Chasky name). Having chosen not to be
  Telegram-compatible, that asymmetry buys nothing and confuses. Adding
  `display_name` while keeping `first_name` for compatibility would be enough.
- **S3 — Publish the effective limits.** `BOTAPI_UPDATES_MAX_LIMIT` and
  `BOTAPI_UPDATES_MAX_TIMEOUT` are configurable, and today the client has to
  hardcode them in order to clamp (G6). Exposing them in `getMe` — or in a
  `getLimits` — lets the SDK adapt to the instance instead of guessing it.
- **S4 — Document per-bot retention.** Approximate `XTRIM` can take
  unacknowledged updates. An author needs to know how long their bot can be down
  before losing messages; that number is not published today.
- **S5 — `Retry-After` on BotSmith's `429`.** Minor. Without the header, a
  `TOO_MANY_ATTEMPTS` client can only guess the backoff.
- **S6 — A developer key for `/bot-management`.** *Not a papercut like S2–S5: it
  decides whether third parties can manage their own bots at all.*

  **Status, 2026-09-11: implemented server-side** as BotSmith delta 22, in
  chaskyapp/backend-api-go#527 — not yet merged or deployed. What the server
  guarantees is described in §2.3.

  Mark the `/bot-management` group `IsPublic` so it skips the global `X-Secret`
  gate, and give the group its own middleware validating
  `x-chasky-dev-secret: sk_…`, scoped to the bots its owner owns. **The bot
  runtime already works exactly this way** — `IsPublic` plus
  `ResolveBotToken` — so this is a pattern in production, not a new design.

  The risk is the same one this repo already survived once: `IsPublic` removes a
  guard, and a replacement that fails open serves bot administration to anyone.
  The middleware must be fail-closed by construction, and tested against an
  **absent** header, not only a wrong one. Full proposal, including what the SDK
  should absorb, in [`02-developer-api.md`](02-developer-api.md).

  **What remains is a live run against that deployment, not a design.** It happens
  outside this repository, which ships no examples and no smoke programs.
- **S7 — A history cursor that survives an empty page.** `getChatHistory`
  filters system messages in its query, but drops some rows after counting the
  page: an attachment message whose files did not load, a document it cannot
  project. A page made only of those comes back as `messages: []` with
  `has_more: true`. The only cursor is the last message's `message_id`, and
  there is none: the client cannot go past that point, and the SDK warns and
  stops there (G16). Returning the position the page reached (for example a
  `next_before_message_id`), or filling the page before answering, closes it.
  Rare, and likelier the smaller the limit.

---

## 14. Out of scope for the first delivery

Attachments and media (the server only does text in v1). Buttons and callbacks.
Inline keyboards. Presence. Message editing and deletion. Groups (the model is one
bot serving many users, each in their own private chat). Bot registration from the
SDK (`POST /bot/register` uses a server-to-server platform key and must not leave
the platform). Webhook. Automatic retry at the handler level.

None of it is ruled out; it is **out of scope for the first delivery**, and in
almost every case for the same reason: the server does not offer it yet.
