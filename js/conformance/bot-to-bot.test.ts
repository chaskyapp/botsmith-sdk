import assert from "node:assert/strict";
import type { BotView, CommandKind } from "../admin/src/types.js";
import { ErrorDescription } from "../src/errors.js";

// The three refusals of bot-to-bot. The SDK decides by code (§10.1): a 403 is
// never retried and a 503 is, which is exactly what PAUSED and UNAVAILABLE
// need (G20). The constants are for the author's own handling, so a bot can
// tell "a person has to write first" from "nobody allowed this".
assert.equal(ErrorDescription.BotToBotNotAllowed, "BOT_TO_BOT_NOT_ALLOWED");
assert.equal(ErrorDescription.BotToBotPaused, "BOT_TO_BOT_PAUSED");
assert.equal(ErrorDescription.BotToBotUnavailable, "BOT_TO_BOT_UNAVAILABLE");

// The owner's consent travels in the owner view as acceptBotMessages, changed
// with its own pair of commands. Type-level: tsc refuses this file if either
// is missing.
const view: BotView = {
  id: "b1",
  name: "O | Brain",
  username: "o_brain",
  description: "",
  state: "active",
  visibility: "private",
  allowGroups: true,
  acceptBotMessages: true,
  webhookUrl: "",
  webhookState: "",
  credentialState: "active",
  credentialVersion: 1,
  metadataVersion: 1,
};
const consent: CommandKind[] = ["acceptbotmessages", "refusebotmessages"];
assert.equal(view.acceptBotMessages, true);
assert.deepEqual(consent, ["acceptbotmessages", "refusebotmessages"]);

console.log("bot-to-bot: ok");
