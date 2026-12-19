import assert from "node:assert/strict";
import { ChaskyBotClient } from "../src/client.js";
import { ChaskyApiError, ErrorDescription, classify } from "../src/errors.js";
import { fileFromBytes } from "../src/files.js";
import { reactionFor } from "../src/reactions.js";
import { redactText, tokenSegment } from "../src/redact.js";

// An organization bot's token starts with bsmt1_ and travels as its own path
// segment; a personal one keeps the bot prefix (G5).
const smith = "bsmt1_0123456789abcdef0123456789abcdef_" + "Zz9-_Aa".repeat(7).slice(0, 43);

assert.equal(tokenSegment(smith), smith);
assert.equal(tokenSegment("bot:b1:00"), "botbot:b1:00");

const urls: string[] = [];
const client = new ChaskyBotClient({
  token: smith,
  baseUrl: "https://example.test/api/v1",
  fetch: async (url) => {
    urls.push(String(url));
    return new Response(JSON.stringify({ ok: true, result: { message_id: "m1", chat: { id: "atria:channel:c1", type: "group" } } }), { status: 200 });
  },
});
await client.sendMessage({ chatId: "atria:channel:c1", text: "hi" });
await client.sendDocument({ chatId: "atria:channel:c1", document: fileFromBytes(new Uint8Array([1]), "a.txt") });
assert.deepEqual(urls, [`https://example.test/api/v1/${smith}/sendMessage`, `https://example.test/api/v1/${smith}/sendDocument`]);

// A token that is not the configured one (a rotation) is still hidden.
const other = "bsmt1_ffffffffffffffffffffffffffffffff_" + "A".repeat(43);
for (const text of [`fetch failed: https://x/api/v1/${other}/getUpdates`, `https://x/api/v1/${other.toUpperCase()}/getUpdates`]) {
  assert.ok(!redactText(text, smith).toLowerCase().includes("ffffffff"), text);
}
assert.ok(!redactText(`https://x/${smith}/y`, smith).includes("0123456789abcdef"));

console.log("smith-token: ok");

// An organization bot's server takes the emoji and rejects a 0x key (G17); a
// personal bot's takes the key. What either refuses is refused locally.
const thumbs = "👍🏽";
assert.equal(reactionFor(smith, thumbs), thumbs);
assert.equal(reactionFor(smith, "0x1F44D 0x1F3FD"), thumbs);
assert.equal(reactionFor(smith, "0x2764 0xFE0F"), "❤️");
assert.equal(reactionFor(smith, ""), "");
assert.equal(reactionFor("bot:b1:00", thumbs), "0x1F44D 0x1F3FD");
assert.equal(reactionFor("bot:b1:00", "0x1F44D"), "0x1F44D");
for (const bad of ["0x1f44d", "‮", "a".repeat(17)]) {
  assert.throws(() => reactionFor(smith, bad), /INVALID_CODE_POINT/, bad);
}
console.log("smith-token reactions: ok");

// origin_update_id goes out only when set, as a number in JSON and as a text
// field in the form; anything but a positive integer is refused before any
// request.
const bodies: string[] = [];
const recorder = new ChaskyBotClient({
  token: smith,
  baseUrl: "https://example.test/api/v1",
  fetch: async (_url, init) => {
    const body = init?.body;
    bodies.push(typeof body === "string" ? body : Buffer.from(await new Response(body as ReadableStream).arrayBuffer()).toString());
    return new Response(JSON.stringify({ ok: true, result: { message_id: "m1", chat: { id: "x", type: "group" } } }), { status: 200 });
  },
});
await recorder.sendMessage({ chatId: "inbox:conv:c1", text: "hi", originUpdateId: 9007199254740991 });
await recorder.sendMessage({ chatId: "inbox:conv:c1", text: "hi" });
await recorder.sendMessage({ chatId: "inbox:conv:c1", text: "hi", originUpdateId: 0 });
await recorder.setMessageReaction({ chatId: "inbox:conv:c1", messageId: "m1", reaction: "👍", originUpdateId: 7 });
await recorder.setMessageReaction({ chatId: "inbox:conv:c1", messageId: "m1", reaction: "0x1F44D" });
await recorder.sendDocument({ chatId: "inbox:conv:c1", document: fileFromBytes(new Uint8Array([1]), "a.txt"), originUpdateId: 11 });
assert.equal(bodies.length, 6);
assert.ok(bodies[0]!.includes('"origin_update_id":9007199254740991'));
assert.ok(!bodies[1]!.includes("origin_update_id"));
assert.ok(!bodies[2]!.includes("origin_update_id"), "0 is left out");
assert.ok(bodies[3]!.includes('"origin_update_id":7') && bodies[3]!.includes('"reaction":"👍"'));
assert.ok(!bodies[4]!.includes("origin_update_id") && bodies[4]!.includes('"reaction":"👍"'), "a key goes as the emoji for a smith");
assert.ok(bodies[5]!.includes('name="origin_update_id"\r\n\r\n11\r\n'));
const sent = bodies.length;
for (const bad of [-1, 1.5, Number.NaN]) {
  await assert.rejects(recorder.sendMessage({ chatId: "x", text: "hi", originUpdateId: bad }), /originUpdateId/);
  await assert.rejects(recorder.setMessageReaction({ chatId: "x", messageId: "m", reaction: "👍", originUpdateId: bad }), /originUpdateId/);
}
assert.equal(bodies.length, sent, "a refused origin_update_id spends no request");

// Every code an organization bot's server adds is a business error: a 403 or a
// 400 on a send is reported and never retried (G7, §10.2).
assert.equal(ErrorDescription.SmithLoopPaused, "SMITH_LOOP_PAUSED");
assert.equal(ErrorDescription.ChatIdInvalid, "CHAT_ID_INVALID");
for (const [code, description] of [
  [400, ErrorDescription.ChatIdInvalid],
  [400, ErrorDescription.MethodNotSupportedOnSurface],
  [400, ErrorDescription.MethodNotSupportedForSmith],
  [403, ErrorDescription.SmithCapabilityNotGranted],
  [403, ErrorDescription.SmithLoopPaused],
  [403, ErrorDescription.SmithsDisabled],
  [403, ErrorDescription.SmithsNotAvailable],
  [403, ErrorDescription.SmithsExternalDisabled],
  [403, ErrorDescription.SmithArchived],
  [400, ErrorDescription.InboxIdRequired],
  [409, ErrorDescription.MaildeskReplyIdempotencyConflict],
] as const) {
  assert.equal(classify(new ChaskyApiError(code, description, "sendMessage"), "call"), "business", description);
}
// The search limit is a 429: transient like any, waited out by its retry_after.
assert.equal(classify(new ChaskyApiError(429, ErrorDescription.SmithFindChatsRateLimited, "findChats", 1000), "call"), "transient");
assert.equal(ErrorDescription.InboxIdRequired, "INBOX_ID_REQUIRED");
assert.equal(ErrorDescription.SmithFindChatsRateLimited, "SMITH_FIND_CHATS_RATE_LIMITED");
assert.equal(ErrorDescription.MaildeskReplyIdempotencyConflict, "MAILDESK_REPLY_IDEMPOTENCY_CONFLICT");
console.log("smith-token origin and errors: ok");

// What a note and a search refuse before they cost a request, and what an
// optional field does when it is not given.
const before = bodies.length;
await assert.rejects(recorder.sendNote({ chatId: "inbox:thread:t", text: "" }), /non-empty text/);
await assert.rejects(recorder.sendNote({ chatId: "inbox:thread:t", text: "x", originUpdateId: -1 }), /originUpdateId/);
await assert.rejects(recorder.findChats({}), /exactly one/);
await assert.rejects(recorder.findChats({ email: "a@b.c", phone: "1" }), /exactly one/);
assert.equal(bodies.length, before, "a refused note or search spends no request");
await recorder.sendMessage({ chatId: "inbox:conv:c1", text: "hi", inboxId: "ib-1", lang: "en" });
await recorder.sendMessage({ chatId: "inbox:conv:c1", text: "hi", inboxId: "", lang: "" });
assert.ok(bodies[before]!.includes('"inbox_id":"ib-1"') && bodies[before]!.includes('"lang":"en"'));
assert.ok(!bodies[before + 1]!.includes("inbox_id") && !bodies[before + 1]!.includes("lang"));
console.log("smith-token notes and search: ok");
