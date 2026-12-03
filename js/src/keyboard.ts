import { ChaskyUsageError } from "./errors.js";
import type {
  InlineKeyboardButton,
  InlineKeyboardMarkup,
  WireInlineKeyboardButton,
  WireInlineKeyboardMarkup,
} from "./types.js";

/** The server's limits for an inline keyboard (G18). */
export const MAX_KEYBOARD_ROWS = 10;
export const MAX_KEYBOARD_BUTTONS_PER_ROW = 8;
export const MAX_KEYBOARD_BUTTONS = 50;
export const MAX_BUTTON_TEXT_CHARACTERS = 64;
export const MAX_CALLBACK_DATA_BYTES = 64;
export const MAX_BUTTON_URL_BYTES = 2048;

/** A button whose tap reaches the bot as a callback query carrying `data`. */
export function callbackButton(text: string, data: string): InlineKeyboardButton {
  return { text, callbackData: data };
}

/** A button that opens an https link. The bot is not told about the tap. */
export function urlButton(text: string, url: string): InlineKeyboardButton {
  return { text, url };
}

/**
 * Builds a keyboard from its rows, top to bottom:
 *
 * ```ts
 * inlineKeyboard(
 *   [callbackButton("Yes", "vote:yes"), callbackButton("No", "vote:no")],
 *   [urlButton("Results", "https://example.com/poll")],
 * )
 * ```
 *
 * Refused with a ChaskyUsageError, naming the server's code, when the server
 * would refuse it (see `validateKeyboard`).
 */
export function inlineKeyboard(...rows: InlineKeyboardButton[][]): InlineKeyboardMarkup {
  const markup = { inlineKeyboard: rows.map((row) => [...row]) };
  validateKeyboard(markup);
  return markup;
}

/**
 * Refuses, before any request, a keyboard the server would answer 400 to, in
 * the server's own order and with its code: REPLY_MARKUP_INVALID for the
 * shape (rows, buttons, text, exactly one of callbackData and url),
 * CALLBACK_DATA_TOO_LONG for data over 64 bytes, BUTTON_URL_INVALID for a url
 * that is not absolute https with a host and no credentials.
 */
export function validateKeyboard(markup: InlineKeyboardMarkup): void {
  const rows = markup.inlineKeyboard;
  if (!Array.isArray(rows) || rows.length === 0 || rows.length > MAX_KEYBOARD_ROWS) {
    invalid("REPLY_MARKUP_INVALID", `a keyboard has 1 to ${MAX_KEYBOARD_ROWS} rows`);
  }
  let total = 0;
  for (const row of rows) {
    if (!Array.isArray(row) || row.length === 0 || row.length > MAX_KEYBOARD_BUTTONS_PER_ROW) {
      invalid("REPLY_MARKUP_INVALID", `a row has 1 to ${MAX_KEYBOARD_BUTTONS_PER_ROW} buttons`);
    }
    total += row.length;
    if (total > MAX_KEYBOARD_BUTTONS) invalid("REPLY_MARKUP_INVALID", `a keyboard has at most ${MAX_KEYBOARD_BUTTONS} buttons`);
    for (const button of row) validateButton(button);
  }
}

function validateButton(button: InlineKeyboardButton): void {
  // The server trims Unicode spaces and counts code points, not UTF-16 units.
  const text = (button.text ?? "").trim();
  if (text === "" || Array.from(text).length > MAX_BUTTON_TEXT_CHARACTERS) {
    invalid("REPLY_MARKUP_INVALID", `a button's text has 1 to ${MAX_BUTTON_TEXT_CHARACTERS} characters`);
  }
  // An empty value counts as absent, as on the server.
  const hasCallback = !!button.callbackData;
  const hasUrl = !!button.url;
  if (hasCallback === hasUrl) invalid("REPLY_MARKUP_INVALID", `button ${JSON.stringify(button.text)} needs exactly one of callbackData and url`);
  if (hasCallback) {
    const bytes = new TextEncoder().encode(button.callbackData).length;
    if (bytes > MAX_CALLBACK_DATA_BYTES) {
      invalid("CALLBACK_DATA_TOO_LONG", `callbackData is ${bytes} bytes; the limit is ${MAX_CALLBACK_DATA_BYTES}`);
    }
    return;
  }
  validateUrl(button.url!);
}

function validateUrl(raw: string): void {
  if (new TextEncoder().encode(raw).length > MAX_BUTTON_URL_BYTES) {
    invalid("BUTTON_URL_INVALID", `a button's url has at most ${MAX_BUTTON_URL_BYTES} bytes`);
  }
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    invalid("BUTTON_URL_INVALID", `${JSON.stringify(raw)} is not an absolute url`);
  }
  if (url.protocol !== "https:" || url.hostname === "" || url.username !== "" || url.password !== "" || /^https:\/\/[^/?#]*@/i.test(raw)) {
    invalid("BUTTON_URL_INVALID", `${JSON.stringify(raw)} must be https, with a host and no user or password`);
  }
}

function invalid(code: string, why: string): never {
  throw new ChaskyUsageError(`${code}: ${why}`);
}

/** Telegram's names, and only the field each button uses (G18, M1). */
export function toWireKeyboard(markup: InlineKeyboardMarkup): WireInlineKeyboardMarkup {
  return {
    inline_keyboard: markup.inlineKeyboard.map((row) =>
      row.map((button) => {
        const wire: WireInlineKeyboardButton = { text: button.text };
        if (button.callbackData) wire.callback_data = button.callbackData;
        if (button.url) wire.url = button.url;
        return wire;
      }),
    ),
  };
}

/** A missing or empty keyboard is no keyboard. */
export function fromWireKeyboard(raw: WireInlineKeyboardMarkup | undefined): InlineKeyboardMarkup | undefined {
  if (!raw || !Array.isArray(raw.inline_keyboard) || raw.inline_keyboard.length === 0) return undefined;
  return {
    inlineKeyboard: raw.inline_keyboard.map((row) =>
      (Array.isArray(row) ? row : []).map((button) => {
        const out: InlineKeyboardButton = { text: button?.text ?? "" };
        if (button?.callback_data) out.callbackData = button.callback_data;
        if (button?.url) out.url = button.url;
        return out;
      }),
    ),
  };
}
