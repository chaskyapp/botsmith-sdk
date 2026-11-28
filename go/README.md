# Go SDK

**Delivery 2. Implemented; conformance runner in `conformance/`.**

- Module: `github.com/chaskyapp/botsmith-sdk/go`, `package chaskybot`. The package
  name does not match the directory on purpose — `package go` is not a thing.
- Release tags carry the **subdirectory prefix**: `go/v0.1.0`, not `v0.1.0`.
  Without the prefix, `go get` fails in a confusing way.
- The import path has **no `chasky-` prefix**, and that is deliberate. A Go module
  path must match the URL the repo actually lives at, so the path is fixed by the
  repository name — and the organization already says `chaskyapp`, exactly as in
  `github.com/chaskyapp/backend-api-go`. Adding the prefix would say *chasky*
  twice and would require renaming the repository.
- Zero dependencies: standard library only.

## Running conformance

```bash
go test ./conformance/ -count=1
```

**`-count=1` is not optional here.** Go's test cache hashes the package's own
files, not `../../conformance/cases/*.json`, which live outside the module. Edit
or add a case without touching Go code and plain `go test` answers
`ok (cached)` without executing anything — a green that proved nothing about the
case you just wrote.

It reads the **same** cases as the TypeScript SDK, from `../conformance/cases`.
Where the TypeScript runner is a CLI, this is a test — that is what a Go
developer runs. Same cases, same verdicts, different shape.

`TestRunnerDetectsAMismatch` keeps the runner honest: it takes a passing case,
makes one expectation impossible, and requires the runner to notice. A runner
that has never failed a case is not a tested runner.

## Shape

The guarantees are identical to the TypeScript SDK; the shape is Go's.

| | TypeScript | Go |
|---|---|---|
| Cancellation | `AbortSignal` | `context.Context` |
| Terminal failure | `onFatal` callback | returned by `Run` |
| Errors | exceptions | error values, `errors.As` |
| Handlers | `bot.on("text", fn)` | `bot.Handle(func(ctx, e) error)` |
| Every update | `bot.on("update", fn)` | `bot.HandleUpdate(func(ctx, u) error)` |
| Attachments | `bot.on("attachment", fn)` | `bot.HandleAttachment(fn)`, then `client.Download(ctx, a)` |
| Send a file | `ctx.replyWithDocument(fileFromPath(p))` | `e.ReplyDocument(ctx, file, DocumentOptions{})` |
| Read history | `for await (const page of ctx.history())` | `pager := e.History(0)`, then `for pager.Next(ctx) { pager.Page() }` and `pager.Err()` |
| React | `ctx.react("👍")` | `e.React(ctx, "👍")` |
| Reply with mentions | `ctx.reply(text, { mentions })` | `e.ReplyWith(ctx, text, ReplyOptions{Mentions: m})` |
| Entry point | `await bot.start()` | `bot.Run(ctx)` blocks |

`Run` returning the terminal error is why this SDK has no `OnFatal`: in Go, an
error that ends the loop belongs in the return value.

- Groups, mentions and rate limits: [Groups](../README.md#groups)
- Contract: [`../docs/00-spec.md`](../docs/00-spec.md)
- Invariant vs idiomatic: [`../docs/01-organization.md`](../docs/01-organization.md) §3
