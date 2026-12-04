# `chasky-botsmith-sdk` — Python SDK

**Delivery 3.** Implemented; conformance runner in [`conformance/`](conformance/).

It arrives last, with the contract already shaken out by two implementations —
which makes it the cheapest of the three, not the least important.

## Shape

The guarantees are identical to the other two SDKs; the shape is Python's.

| | TypeScript | Go | Python |
|---|---|---|---|
| Concurrency | `AbortSignal` | `context.Context` | `asyncio` |
| Terminal failure | `onFatal` callback | returned by `Run` | **raised** |
| Handlers | `bot.on("text", fn)` | `bot.Handle(fn)` | `@bot.on_text` |
| Every update | `bot.on("update", fn)` | `bot.HandleUpdate(fn)` | `@bot.on_update` |
| Attachments | `bot.on("attachment", fn)` | `bot.HandleAttachment(fn)` | `@bot.on_attachment`, then `client.download(a)` |
| Send a file | `ctx.replyWithDocument(fileFromPath(p))` | `e.ReplyDocument(ctx, file, opts)` | `event.reply_document(InputFile.from_path(p))` |
| Read history | `ctx.history({ limit })` | `e.History(ctx, opts)` | `event.history(limit=...)` |
| React | `ctx.react("👍")` | `e.React(ctx, "👍")` | `await event.react("👍")` |
| Reply with mentions | `ctx.reply(text, { mentions })` | `e.ReplyWith(ctx, text, opts)` | `event.reply(text, mentions=...)` |
| Entry point | `await bot.start()` | `bot.Run(ctx)` | `await bot.run()` |
| Conformance | a CLI | `go test` | `unittest` |

There is no `on_fatal`: in Python an error that ends the loop is an exception,
and callers already know how to handle one. Cancel the task to stop the bot.

```python
bot = Bot(token=os.environ["CHASKY_BOT_TOKEN"])

@bot.command("start")
async def start(event: Event) -> None:
    await event.reply("Hello.")

@bot.on_text
async def echo(event: Event) -> None:
    await event.reply(f"You said: {event.message.text}")

await bot.run()
```

### The command menu

`set_my_commands` declares the list people see when they type `/` or tap
«Menu». It only helps them write the command: the bot still receives a plain
text message and has to handle any other text too.

```python
await bot.set_my_commands([
    BotCommand("start", "Start the bot"),
    BotCommand("menu", "The usual buttons"),
])
commands = await bot.get_my_commands()  # in the order people see them
await bot.delete_my_commands()          # the same as set_my_commands([])
```

The list is checked before any request and refused with a `UsageError` that
starts with the server's code: `COMMANDS_INVALID` (more than 100 commands, a
description that is empty after trimming, over 256 characters or with a line
break, or over 32 KB in all), `COMMAND_NAME_INVALID` (a name outside
`[a-z0-9_]{1,32}`: `/menu` and `Menu` are refused, never fixed) and
`COMMAND_DUPLICATED`. `scope` and `language_code` are reserved: only the
default is accepted, and anything else raises `SCOPE_NOT_SUPPORTED` or
`LANGUAGE_CODE_NOT_SUPPORTED`. Sending the list the server already has changes
nothing, so a bot can declare its menu on every start. The bot's methods retry
a 429 (waiting `retry_after`), a 5xx and the network; `Client`'s do not.

Groups, mentions and rate limits work the same in all three SDKs: see
[Groups](../README.md#groups).

## The one dependency

`httpx`, and it is not reached for lightly. Go and Node ship async HTTP in their
standard library; Python does not. The alternative is `urllib` on a thread pool,
and a 30-second long poll blocking a thread with poor cancellation is worse than
one well-maintained dependency.

The conformance runner, by contrast, is **stdlib only** — its fake server is
`http.server` on a thread — so checking the SDK installs nothing beyond `httpx`.

## Running conformance

```bash
python -m venv .venv && .venv/bin/pip install -e . && .venv/bin/python -m unittest conformance.test_conformance -v
```

It reads the **same** cases as the other two SDKs, from `../conformance/cases`.

`test_runner_detects_a_mismatch` keeps the runner honest: it takes a passing
case, makes one expectation impossible, and requires the runner to notice. A
runner that has never failed a case is not a tested runner.

- Contract: [`../docs/00-spec.md`](../docs/00-spec.md)
- Invariant vs idiomatic: [`../docs/01-organization.md`](../docs/01-organization.md) §3
