import assert from "node:assert/strict";
import { ChaskyBotClient } from "../src/client.js";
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
