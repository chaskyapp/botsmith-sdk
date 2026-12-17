/**
 * Token redaction (G5). Not a logging convenience — a correctness requirement.
 *
 * The token travels in the URL path, so an HTTP client embeds it in its OWN
 * errors: a plain "connection refused" is enough to write the credential into a
 * log. The Error is contaminated before anyone touches it, and the author cannot
 * defend against that because they do not know the error has a URL inside.
 *
 * Everything crossing the SDK boundary goes through here first.
 */

const REDACTED = "<REDACTED>";
/**
 * Starts every organization bot's token. The server sends a path segment to the
 * organization-bot resolver only when it starts with this.
 */
export const SMITH_TOKEN_PREFIX = "bsmt1_";

/**
 * The path segment the token travels as: a personal token goes after `bot`, an
 * organization bot's token goes as it is. Prefixing the second one reads as a
 * malformed personal token on the server and the bot never connects.
 */
export function tokenSegment(token: string): string {
  return token.startsWith(SMITH_TOKEN_PREFIX) ? token : `bot${token}`;
}

/** Catch a token other than the configured one, e.g. after a rotation. */
const BOT_PATH = /\/bot[^/\s]+/g;
/** An organization bot's segment has no `bot` prefix. */
const SMITH_PATH = /\/bsmt1_[^/\s]+/gi;

export function redactText(text: string, token: string): string {
  const withoutToken = token ? text.split(token).join(REDACTED) : text;
  return withoutToken.replace(SMITH_PATH, `/${SMITH_TOKEN_PREFIX}${REDACTED}`).replace(BOT_PATH, `/bot${REDACTED}`);
}

/**
 * Returns a NEW error with redacted text. The original is never mutated: it may
 * be shared, and a mutation would be a side effect on someone else's object.
 *
 * `cause` is walked recursively — that is where fetch keeps the real network
 * error, and therefore where the URL usually is.
 */
export function redactError(error: unknown, token: string): Error {
  if (!(error instanceof Error)) {
    return new Error(redactText(String(error), token));
  }
  const clean = new Error(redactText(error.message, token));
  clean.name = error.name;
  if (error.stack) clean.stack = redactText(error.stack, token);
  if (error.cause !== undefined) {
    Object.defineProperty(clean, "cause", {
      value: redactError(error.cause, token),
      configurable: true,
      writable: true,
    });
  }
  return clean;
}
