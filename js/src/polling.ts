import type { ChaskyBotClient } from "./client.js";
import { classify, retryDelayMs } from "./errors.js";
import type { Update } from "./types.js";

export interface TransportDeps {
  client: ChaskyBotClient;
  /** Called once per NEW update, in ascending order. May throw; the loop survives. */
  onUpdate: (update: Update) => Promise<void>;
  /** Recoverable problems, already redacted. */
  onError: (error: unknown) => void;
  /** The bot cannot continue. Called once, then the loop ends. */
  onFatal: (error: unknown) => void;
  signal: AbortSignal;
}

/**
 * The seam for D4. Today `polling` is the only implementation; when the server
 * grows outbound webhooks, `webhook()` joins it and the author's handlers do not
 * change. That is the whole promise — nothing about a webhook transport's shape
 * is committed here (§11). `parseUpdate` and `verifyWebhookSecret` are what an
 * author's own HTTP handler needs today.
 */
export interface Transport {
  readonly kind: string;
  run(deps: TransportDeps): Promise<void>;
}

/**
 * The long-poll timeout the runtime uses when `timeoutSeconds` is not set. The
 * server's own default is 0, which answers immediately; a loop that asks again
 * with no pause is short polling in a tight loop, so the runtime never leaves
 * the timeout unset.
 */
export const DEFAULT_POLL_TIMEOUT_SECONDS = 25;

/** How often the runtime polls again while the organization has BotSmith off. */
export const DEFAULT_PAUSED_RETRY_MS = 30_000;

export interface PollingOptions {
  limit?: number | undefined;
  /**
   * Long-poll timeout. `undefined` means "not set" and uses
   * {@link DEFAULT_POLL_TIMEOUT_SECONDS}; an explicit `0` is honoured as short
   * polling. Values above the server maximum are clamped by the client.
   */
  timeoutSeconds?: number | undefined;
  /** First retry delay for transient failures; doubles, with jitter. */
  retryBaseMs?: number | undefined;
  retryMaxMs?: number | undefined;
  /**
   * Wait between polls while the organization has BotSmith turned off (a
   * `403 SMITHS_DISABLED` from the poll). Defaults to
   * {@link DEFAULT_PAUSED_RETRY_MS}.
   */
  pausedRetryMs?: number | undefined;
}

export function polling(options: PollingOptions = {}): Transport {
  return {
    kind: "polling",
    run: (deps) => runPollingLoop(options, deps),
  };
}

async function runPollingLoop(options: PollingOptions, deps: TransportDeps): Promise<void> {
  const { client, onUpdate, onError, onFatal, signal } = deps;
  const baseMs = options.retryBaseMs ?? 250;
  const maxMs = options.retryMaxMs ?? 8000;
  const pausedRetryMs = options.pausedRetryMs ?? DEFAULT_PAUSED_RETRY_MS;
  const timeoutSeconds = options.timeoutSeconds ?? DEFAULT_POLL_TIMEOUT_SECONDS;

  /**
   * The ENTIRE state of the loop: one integer.
   *
   * It is both the dedup threshold (G3) and the source of the offset (G2), which
   * are the same number — `offset === lastSeen + 1` holds at all times. Keeping
   * two fields in sync would be a bug waiting for the day they diverge.
   */
  let lastSeen = -1;
  let consecutiveFailures = 0;
  // True from the first SMITHS_DISABLED until a poll succeeds, so the pause is
  // reported once and not on every poll while it lasts.
  let paused = false;

  while (!signal.aborted) {
    let batch: Update[];
    try {
      batch = await client.getUpdates(
        { offset: lastSeen + 1, limit: options.limit, timeoutSeconds },
        signal,
      );
      consecutiveFailures = 0;
      paused = false;
    } catch (error) {
      if (signal.aborted) return;
      const errorClass = classify(error, "poll");
      if (errorClass === "paused") {
        // An administrator turned BotSmith off for the organization. It is a
        // pause: the token works again when it is turned on, so the bot waits
        // instead of stopping (§10.2).
        if (!paused) {
          paused = true;
          onError(error);
        }
        await sleep(pausedRetryMs, signal);
        continue;
      }
      if (errorClass === "terminal") {
        // 401, 403 and 409 while polling all mean the same thing: this bot is
        // not going to be allowed to poll. Retrying a 409 in particular is an
        // eviction war — two instances displacing each other forever, neither
        // processing anything (§3.1).
        onFatal(error);
        return;
      }
      onError(error);
      consecutiveFailures++;
      await sleep(retryDelayMs(error, backoffMs(consecutiveFailures, baseMs, maxMs)), signal);
      continue;
    }

    for (const update of batch) {
      if (signal.aborted) return;
      // G3: a threshold, not a data structure. The server delivers in strictly
      // ascending order and emits no regressive ids, so anything at or below the
      // threshold is a redelivery — including a full stream replay after the
      // consumer group is recreated, where a finite window would fail.
      if (update.updateId <= lastSeen) continue;

      // G2, and the order is the point: the cursor advances BEFORE the handler
      // runs, so a handler that throws cannot pin the bot on one update forever.
      // `offset` is a read cursor, not a business acknowledgement.
      lastSeen = update.updateId;

      try {
        await onUpdate(update);
      } catch (error) {
        onError(error);
      }
    }
  }
}

function backoffMs(attempt: number, baseMs: number, maxMs: number): number {
  const exponential = Math.min(maxMs, baseMs * 2 ** (attempt - 1));
  // Jitter so that many bots recovering from one outage do not resynchronise
  // into a thundering herd against the API.
  return Math.round(exponential * (0.5 + Math.random() * 0.5));
}

export function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  if (ms <= 0) return Promise.resolve();
  return new Promise((resolve) => {
    const timer = setTimeout(finish, ms);
    function finish(): void {
      clearTimeout(timer);
      signal?.removeEventListener("abort", finish);
      resolve();
    }
    signal?.addEventListener("abort", finish, { once: true });
  });
}
