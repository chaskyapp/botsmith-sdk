import assert from "node:assert/strict";
import { ChaskyBotClient } from "../src/client.js";

// An organization bot receives the person's handle inside the organization as
// from.username, only when the person has one. Absent stays absent and "" stays
// "": the SDK never fills one in nor drops the other (G9).
const result = [
  {
    update_id: 5,
    message: {
      message_id: "m5",
      from: { id: "u1", name: "Ana", is_bot: false, username: "Ana.Pérez" },
      chat: { id: "c-group", type: "group", title: "Org" },
      date: 1795800089,
      text: "hola",
      reply_to_message: { message_id: "m4", from: { id: "u2", name: "Bruno", username: "" }, text: "?" },
    },
  },
  { update_id: 6, callback_query: { id: "cq", from: { id: "u1", name: "Ana" }, data: "x" } },
];

const client = new ChaskyBotClient({
  token: "t",
  baseUrl: "https://example.test/api/v1",
  fetch: async () => new Response(JSON.stringify({ ok: true, result }), { status: 200 }),
});

const [withHandle, withoutHandle] = await client.getUpdates({ timeoutSeconds: 0 });
assert.equal(withHandle?.message?.from.username, "Ana.Pérez");
assert.equal(withHandle?.message?.replyToMessage?.from.username, "");
assert.ok(withoutHandle?.callbackQuery);
assert.equal("username" in withoutHandle.callbackQuery.from, false);

console.log("username: ok");
