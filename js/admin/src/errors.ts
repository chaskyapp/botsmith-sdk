/**
 * Admin errors are a SEPARATE type from the runtime's, and that separation
 * is requirement R-B in §6 of the contract, not a stylistic choice.
 *
 * A `409` means STOP on the runtime (another instance evicted you) and RE-READ
 * AND RETRY here. With one shared error type, an `if (err.code === 409) retry()`
 * written for management and reused in the runtime puts two bots into an
 * eviction war. With two types, that `if` does not compile against the wrong
 * surface.
 */

import type { RebindResult } from "./types.js";

/** The envelope's string codes. Unlike the runtime, the code IS a string here. */
export type AdminCode =
  | "INVALID_INPUT"
  | "UNAUTHORIZED"
  | "FORBIDDEN"
  | "NOT_FOUND"
  | "STALE_STATE"
  | "QUOTA_EXCEEDED"
  | "TOO_MANY_ATTEMPTS"
  | "UNAVAILABLE"
  | "RECOVERY_REQUIRED"
  /** `rebind` with a developer key that names another key as `to`. Not lost access. */
  | "WEBHOOK_KEY_MISMATCH"
  /** `rebind` with `from` equal to `to`. */
  | "WEBHOOK_KEY_SAME"
  /** The preview does not resolve to a key of the caller. */
  | "WEBHOOK_KEY_NOT_FOUND"
  /** `rebind` from a session without `to`. A developer key never gets it. */
  | "WEBHOOK_KEY_REQUIRED"
  /** The target key was revoked while `rebind` moved webhooks onto it. See {@link AdminError.result}. */
  | "WEBHOOK_KEY_REVOKED"
  | "UNKNOWN";

export class AdminError extends Error {
  readonly code: AdminCode;
  readonly status: number;
  readonly method: string;
  /**
   * What a `rebind` moved before it failed. Set only on `WEBHOOK_KEY_REVOKED`:
   * the target key was revoked mid-call, so these webhooks ARE bound to it now
   * and the server suspends them within seconds. Move them again to a live
   * key, then reactivate them.
   */
  readonly result: RebindResult | undefined;

  constructor(code: AdminCode, status: number, method: string, result?: RebindResult) {
    super(`${method} failed: ${code}`);
    this.name = "AdminError";
    this.code = code;
    this.status = status;
    this.method = method;
    this.result = result;
  }

  /**
   * True when re-reading the current revision and retrying is the right move.
   *
   * `STALE_STATE` is the whole point of the dialogue's optimistic concurrency:
   * someone else advanced it, so read `dialogue()` again and resend with the
   * revision you just saw.
   */
  get retryable(): boolean {
    return this.code === "STALE_STATE" || this.code === "UNAVAILABLE";
  }

  /**
   * True only when administration is actually gone.
   *
   * `QUOTA_EXCEEDED` and `TOO_MANY_ATTEMPTS` are deliberately NOT `FORBIDDEN`
   * on the server — its own comment explains why: a caller treats 403 as "your
   * administration was revoked" and tears the session down, while a quota
   * reached is normal and recoverable. Reporting either as lost access lies to
   * the user about what happened.
   */
  get accessLost(): boolean {
    return this.code === "UNAUTHORIZED" || this.code === "FORBIDDEN";
  }
}

export class AdminTransportError extends Error {
  override readonly cause: unknown;

  constructor(message: string, cause: unknown) {
    super(message);
    this.name = "AdminTransportError";
    this.cause = cause;
  }
}

const STATUS_TO_CODE: Record<number, AdminCode> = {
  400: "INVALID_INPUT",
  401: "UNAUTHORIZED",
  403: "FORBIDDEN",
  404: "NOT_FOUND",
  409: "STALE_STATE",
  422: "QUOTA_EXCEEDED",
  429: "TOO_MANY_ATTEMPTS",
  503: "UNAVAILABLE",
};

/** Prefer the envelope's code; fall back to the status when it is absent. */
export function codeFor(envelopeCode: unknown, status: number): AdminCode {
  if (typeof envelopeCode === "string" && envelopeCode) return envelopeCode as AdminCode;
  return STATUS_TO_CODE[status] ?? "UNKNOWN";
}
