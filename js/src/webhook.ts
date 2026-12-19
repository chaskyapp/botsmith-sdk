import { timingSafeEqual } from "node:crypto";
import { toUpdate } from "./client.js";
import { ChaskyUsageError } from "./errors.js";
import type { Update } from "./types.js";

/** The header that carries the secret token on a webhook delivery (§11). */
export const WEBHOOK_SECRET_HEADER = "X-Chasky-Bot-Api-Secret-Token";

/**
 * Reads the body of a webhook delivery: one update, in exactly the shape of one
 * element of `getUpdates`' result. Returns the same `Update` the polling loop
 * would hand a handler, with `raw` set to the parsed body (G10).
 */
export function parseUpdate(body: string | object): Update {
  let parsed: unknown = body;
  if (typeof body === "string") {
    try {
      parsed = JSON.parse(body);
    } catch {
      throw new ChaskyUsageError("the webhook body is not JSON");
    }
  }
  if (typeof parsed !== "object" || parsed === null || typeof (parsed as { update_id?: unknown }).update_id !== "number") {
    throw new ChaskyUsageError("the webhook body is not an update: it has no numeric update_id");
  }
  return toUpdate(parsed as Parameters<typeof toUpdate>[0]);
}

type HeaderBag = Headers | Record<string, string | string[] | undefined>;

/**
 * Whether the delivery carries the secret you registered, compared in constant
 * time. False when the secret or the header is empty or missing: an unset
 * secret must never accept an unsigned request. Takes a plain headers object
 * (any case, as Node's `req.headers`) or a `Headers` instance.
 */
export function verifyWebhookSecret(headers: HeaderBag, secret: string): boolean {
  const got = readHeader(headers, WEBHOOK_SECRET_HEADER);
  if (!secret || !got) return false;
  const a = Buffer.from(got);
  const b = Buffer.from(secret);
  // timingSafeEqual throws on different lengths; a length mismatch is a
  // mismatch, and the secret's length is not what the comparison protects.
  return a.length === b.length && timingSafeEqual(a, b);
}

function readHeader(headers: HeaderBag, name: string): string {
  if (typeof (headers as Headers).get === "function") return (headers as Headers).get(name) ?? "";
  const wanted = name.toLowerCase();
  for (const [key, value] of Object.entries(headers as Record<string, string | string[] | undefined>)) {
    if (key.toLowerCase() !== wanted) continue;
    const first = Array.isArray(value) ? value[0] : value;
    return first ?? "";
  }
  return "";
}
