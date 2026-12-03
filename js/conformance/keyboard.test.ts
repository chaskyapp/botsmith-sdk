import assert from "node:assert/strict";
import { ChaskyBotClient } from "../src/client.js";
import { ChaskyUsageError } from "../src/errors.js";
import { fileFromBytes } from "../src/files.js";
import { callbackButton, inlineKeyboard, urlButton, validateKeyboard } from "../src/keyboard.js";
import type { InlineKeyboardButton } from "../src/types.js";

// The server's rules for a keyboard (BK1 of botapi-botones), checked locally so
// a refused keyboard never costs a request (G18). The conformance cases pin the
// callback_data boundary; this file pins the rest of the table.
function refusedWith(rows: InlineKeyboardButton[][], code: string): void {
  assert.throws(
    () => validateKeyboard({ inlineKeyboard: rows }),
    (error: unknown) => error instanceof ChaskyUsageError && error.message.startsWith(`${code}:`),
    `expected ${code}`,
  );
}

const yes = callbackButton("Yes", "vote:yes");
const row = (n: number) => Array.from({ length: n }, (_, i) => callbackButton(`b${i}`, `d${i}`));

// Shape: REPLY_MARKUP_INVALID.
refusedWith([], "REPLY_MARKUP_INVALID");
refusedWith([[]], "REPLY_MARKUP_INVALID");
refusedWith(Array.from({ length: 11 }, () => [yes]), "REPLY_MARKUP_INVALID");
refusedWith([row(9)], "REPLY_MARKUP_INVALID");
refusedWith([row(8), row(8), row(8), row(8), row(8), row(8), row(3)], "REPLY_MARKUP_INVALID"); // 51 buttons
refusedWith([[callbackButton("   ", "x")]], "REPLY_MARKUP_INVALID");
refusedWith([[callbackButton("é".repeat(65), "x")]], "REPLY_MARKUP_INVALID");
refusedWith([[{ text: "both", callbackData: "x", url: "https://example.com" }]], "REPLY_MARKUP_INVALID");
refusedWith([[{ text: "neither" }]], "REPLY_MARKUP_INVALID");
refusedWith([[callbackButton("empty data", "")]], "REPLY_MARKUP_INVALID");

// Data is counted in bytes: 33 two-byte characters are 66 bytes.
refusedWith([[callbackButton("Yes", "é".repeat(33))]], "CALLBACK_DATA_TOO_LONG");

// Urls: https only, absolute, with a host and no credentials.
for (const url of ["http://example.com", "javascript:alert(1)", "tel:+15551234", "chasky://chat", "https://", "/relative", "https://user:pw@example.com", "https://user@example.com", `https://example.com/${"a".repeat(2048)}`]) {
  refusedWith([[urlButton("Link", url)]], "BUTTON_URL_INVALID");
}

// Within every limit: 10 rows, 50 buttons, 64-character text (with emoji counted
// as one each), 64-byte data.
validateKeyboard({ inlineKeyboard: [row(8), row(8), row(8), row(8), row(8), row(6), [yes], [yes], [yes], [yes]] });
validateKeyboard({ inlineKeyboard: [[callbackButton("👍".repeat(64), "x".repeat(64)), urlButton("Docs", "https://example.com/a?b=c#d")]] });

// The helper validates as it builds.
assert.throws(() => inlineKeyboard([]), ChaskyUsageError);
assert.deepEqual(inlineKeyboard([yes], [urlButton("Docs", "https://example.com")]).inlineKeyboard.length, 2);

// sendDocument carries the keyboard as a text field holding the JSON object,
// and refuses a bad one before reading or sending the file.
let sent = "";
let requests = 0;
const fetchStub: typeof fetch = async (_url, init) => {
  requests++;
  const chunks: Uint8Array[] = [];
  for await (const chunk of init?.body as ReadableStream<Uint8Array>) chunks.push(chunk);
  sent = Buffer.concat(chunks).toString("utf8");
  const result = { message_id: "m1", chat: { id: "c1", type: "private" }, date: 1, text: "" };
  return new Response(JSON.stringify({ ok: true, result }), { status: 200 });
};
const client = new ChaskyBotClient({ token: "t", baseUrl: "https://example.test/api/v1", fetch: fetchStub });
const document = fileFromBytes(new Uint8Array([1, 2, 3]), "a.bin");
await client.sendDocument({ chatId: "c1", document, replyMarkup: inlineKeyboard([yes]) });
assert.match(sent, /name="reply_markup"\r\n\r\n\{"inline_keyboard":\[\[\{"text":"Yes","callback_data":"vote:yes"\}\]\]\}\r\n/);
await assert.rejects(
  client.sendDocument({ chatId: "c1", document, replyMarkup: { inlineKeyboard: [[urlButton("Link", "http://x.y")]] } }),
  /BUTTON_URL_INVALID/,
);
assert.equal(requests, 1);

// answerCallbackQuery refuses an answer the server would refuse.
await assert.rejects(client.answerCallbackQuery({ callbackQueryId: "cq", text: "x".repeat(201) }), /TEXT_TOO_LONG/);
assert.equal(requests, 1);

// The edits refuse what the server would refuse, before any request: an empty
// text, and a keyboard out of bounds. Removing a keyboard is not one of them.
await assert.rejects(client.editMessageText({ chatId: "c1", messageId: "m1", text: "" }), ChaskyUsageError);
await assert.rejects(
  client.editMessageText({ chatId: "c1", messageId: "m1", text: "x", replyMarkup: { inlineKeyboard: [] } }),
  /REPLY_MARKUP_INVALID/,
);
await assert.rejects(
  client.editMessageReplyMarkup({ chatId: "c1", messageId: "m1", replyMarkup: { inlineKeyboard: [[urlButton("Link", "http://x.y")]] } }),
  /BUTTON_URL_INVALID/,
);
assert.equal(requests, 1);

console.log("inline keyboard: ok");
