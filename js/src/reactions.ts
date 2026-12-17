import { ChaskyUsageError } from "./errors.js";
import { SMITH_TOKEN_PREFIX } from "./redact.js";

/** The server's ceiling on code points in one reaction key. */
export const MAX_REACTION_CODE_POINTS = 16;

/** One canonical piece: `0x`, then 1 to 6 upper-case hex digits, no leading zero. */
const PIECE = "0x[1-9A-F][0-9A-F]{0,5}";
const CANONICAL_KEY = new RegExp(`^${PIECE}( ${PIECE})*$`);

/** Unicode's Bidi_Control set: they reorder the text around the chip. */
const BIDI_CONTROLS = new Set([0x061c, 0x200e, 0x200f, 0x202a, 0x202b, 0x202c, 0x202d, 0x202e, 0x2066, 0x2067, 0x2068, 0x2069]);

/**
 * Turns an emoji into the key reactions travel as (G17): each code point as
 * `0x` and upper-case hex without padding, joined by one space. `"👍🏽"` is
 * `"0x1F44D 0x1F3FD"` and `"❤️"` is `"0x2764 0xFE0F"`.
 *
 * A canonical key is returned as is, so a key can be passed where an emoji
 * is expected. Anything else starting with `0x` looks like a key and is not
 * one: it is refused instead of being read as text, which would react with
 * the characters `0x1f44d` rather than a thumbs up. The empty string stays
 * empty: it removes the bot's reaction.
 *
 * Refused with a ChaskyUsageError naming INVALID_CODE_POINT, before any
 * request, for exactly what the server refuses: more than 16 code points, a
 * control character, a bidirectional control or a lone surrogate.
 */
export function reactionKey(reaction: string): string {
  if (reaction === "") return "";
  let points: number[];
  if (/^0x/i.test(reaction)) {
    if (!CANONICAL_KEY.test(reaction)) invalid(reaction, "a key must be 0x and upper-case hex without leading zeros, joined by one space");
    points = reaction.split(" ").map((piece) => Number.parseInt(piece.slice(2), 16));
  } else {
    // for...of walks code points, not UTF-16 units: a surrogate pair is one
    // emoji, and splitting it would send two halves the server refuses.
    points = Array.from(reaction, (char) => char.codePointAt(0)!);
  }
  if (points.length > MAX_REACTION_CODE_POINTS) {
    invalid(reaction, `at most ${MAX_REACTION_CODE_POINTS} code points, got ${points.length}`);
  }
  for (const point of points) {
    if (point > 0x10ffff || (point >= 0xd800 && point <= 0xdfff)) invalid(reaction, "not a Unicode scalar value");
    if (point < 0x20 || BIDI_CONTROLS.has(point)) invalid(reaction, "control characters are not part of any emoji");
  }
  return points.map((point) => `0x${point.toString(16).toUpperCase()}`).join(" ");
}

/**
 * What a reaction travels as for this token (G17). A personal bot sends the
 * code-point key. An organization bot's server validates a real emoji and
 * rejects a `0x` key, so it sends the emoji: what the author wrote, or the one
 * a canonical key names. Both go through `reactionKey` first, so what is
 * refused for one kind is refused for the other.
 */
export function reactionFor(token: string, reaction: string): string {
  const key = reactionKey(reaction);
  if (!token.startsWith(SMITH_TOKEN_PREFIX) || key === "") return key;
  return key
    .split(" ")
    .map((piece) => String.fromCodePoint(Number.parseInt(piece.slice(2), 16)))
    .join("");
}

function invalid(reaction: string, why: string): never {
  throw new ChaskyUsageError(`INVALID_CODE_POINT: ${JSON.stringify(reaction)} is not a reaction (${why})`);
}
