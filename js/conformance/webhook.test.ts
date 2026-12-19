import assert from "node:assert/strict";
import { WEBHOOK_SECRET_HEADER, parseUpdate, verifyWebhookSecret } from "../src/webhook.js";

// A webhook delivery is one update in the shape of one getUpdates element:
// message.date is Unix seconds, a number, which is what decoding straight into
// the public Update gets wrong.
const body = JSON.stringify({
  update_id: 41,
  message: {
    message_id: "m41",
    from: { id: "u1", name: "Ana", is_bot: false },
    chat: { id: "atria:ch:6f1d2c9e-3b7a-4c55-9a10-0d2f4b8e7a11", type: "group", title: "Ops" },
    date: 1795800089,
    text: "hola",
  },
});

for (const input of [body, JSON.parse(body) as object]) {
  const update = parseUpdate(input);
  assert.equal(update.updateId, 41);
  assert.equal(update.message?.text, "hola");
  assert.equal(update.message?.date.getTime(), 1795800089 * 1000);
  assert.equal(update.message?.chat.id, "atria:ch:6f1d2c9e-3b7a-4c55-9a10-0d2f4b8e7a11");
  assert.equal(update.message?.from.isBot, false);
  assert.deepEqual(update.raw, JSON.parse(body));
}

assert.throws(() => parseUpdate("not json"), /not JSON/);
assert.throws(() => parseUpdate({ message: {} }), /update_id/);

// An unset secret must never accept an unsigned request.
assert.equal(WEBHOOK_SECRET_HEADER, "X-Chasky-Bot-Api-Secret-Token");
assert.equal(verifyWebhookSecret({ "x-chasky-bot-api-secret-token": "s3cret" }, "s3cret"), true);
assert.equal(verifyWebhookSecret({ [WEBHOOK_SECRET_HEADER]: "s3cret" }, "s3cret"), true);
assert.equal(verifyWebhookSecret({ "X-CHASKY-BOT-API-SECRET-TOKEN": ["s3cret"] }, "s3cret"), true);
assert.equal(verifyWebhookSecret(new Headers({ [WEBHOOK_SECRET_HEADER]: "s3cret" }), "s3cret"), true);
assert.equal(verifyWebhookSecret({ "x-chasky-bot-api-secret-token": "other" }, "s3cret"), false);
assert.equal(verifyWebhookSecret({ "x-chasky-bot-api-secret-token": "s3cret-and-more" }, "s3cret"), false);
assert.equal(verifyWebhookSecret({}, "s3cret"), false);
assert.equal(verifyWebhookSecret({ "x-chasky-bot-api-secret-token": "s3cret" }, ""), false);
assert.equal(verifyWebhookSecret({}, ""), false);

console.log("webhook: ok");
