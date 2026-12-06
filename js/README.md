# `@chasky/botsmith-sdk` — TypeScript SDK

**Delivery 1. Runtime implemented — 56/56 conformance, and run against a live
server.**

Written in TypeScript, publishing compiled JS plus `.d.ts`. The types are **part
of the public contract**, not documentation: half the traps this SDK exists to
absorb are shape traps.

One package ships from here: `@chasky/botsmith-sdk`, the bot runtime, which needs
only a bot token. Administration — a developer key, `sk_...` — is a separate
package, [`@chasky/botsmith-sdk-admin`](admin/README.md), published from
[`admin/`](admin/) (D14 in §12 of the contract).

They share no code: separate constructors, separate error types, and neither
imports from the other. See requirements R-A through R-D in §6 of the contract.

## Running conformance

The runner lives in [`conformance/`](conformance/) and reads the shared cases from
[`../conformance/cases/`](../conformance/cases/).

```bash
npm install
npm run conformance -- --factory ./fixtures/naive-bot.ts
```

That fixture is a deliberately naive bot. Cases fail against it **for their own
reason** — and a couple pass, because the naive bot does not violate every
guarantee. A mixed result is the point: a suite that rejects everything proves as
little as one that accepts everything. See "Validating a runner" in
[`../conformance/README.md`](../conformance/README.md).

Once the SDK exports its adapter, drop the flag:

```bash
npm run conformance
```

Add `--only g7` to run a subset.

The management half has its own fixture, which makes the one mistake `m1` exists
to catch — sending `null` for an unset optional instead of omitting it:

```bash
npm run conformance -- --management-factory ./fixtures/broken-management.ts --only m
```

`m1` must fail against it. If it passes, the runner is not checking bodies.

## What the SDK has to expose

The runner is written against [`conformance/adapter.ts`](conformance/adapter.ts)
and nothing else. The SDK provides `src/conformance-adapter.ts` exporting a
`BotFactory`. Keeping that interface thin is deliberate: anything richer would let
a case assert something idiomatic, and cases verify observable behaviour only.

- Contract: [`../docs/00-spec.md`](../docs/00-spec.md)
- What must be identical across the three SDKs and what must not:
  [`../docs/01-organization.md`](../docs/01-organization.md) §3

## Command menu

The app shows a bot's commands when someone types `/` in a chat with it, or
taps «Menu». The bot declares that list itself; it is not derived from the
handlers registered with `bot.command()`.

```ts
const bot = createBot({ token: process.env.CHASKY_BOT_TOKEN! });

bot.command("puesto", (ctx) => ctx.reply("Which stall?"));

// The same list on every start changes nothing and spends no quota.
await bot.setMyCommands([
  { command: "menu", description: "The usual buttons" },
  { command: "puesto", description: "What is at a stall · /puesto A12" },
]);
await bot.start();
```

- `bot.setMyCommands(list)` replaces the whole menu, in the order people see
  it; `[]` clears it, like `bot.deleteMyCommands()`. `bot.getMyCommands()`
  reads it back. The three retry a transient failure, waiting what a `429`
  asks for.
- A list the server would refuse throws a `ChaskyUsageError` naming its code,
  before any request: up to 100 commands; a name of 1 to 32 characters of
  `a-z`, `0-9` and `_`, without the slash (`/menu` and `Menu` are refused,
  never fixed); a description of 1 to 256 characters on one line, counted
  after trimming spaces; 32 KB in all; no repeated names. `validateCommands`
  runs the same check on its own.
- `scope` and `languageCode` are reserved: only `{ type: "default" }` and an
  empty language are accepted today, anything else is refused locally.
- The menu only helps people type. Choosing `/puesto` writes `/puesto ` in the
  box, and the bot receives a plain text message, which a `bot.command()`
  handler can take. Any other text still arrives.
- The raw calls, which do not retry, are `client.setMyCommands({ commands })`,
  `client.getMyCommands()` and `client.deleteMyCommands()`.
- A server without the menu answers these methods with a `404` that has no
  envelope, which the SDK reads as a transport error and retries before
  throwing it. A bot that declares its menu on start should catch that error,
  log it and keep running.
