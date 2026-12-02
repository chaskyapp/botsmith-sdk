import assert from "node:assert/strict";
import { ChaskyBotClient } from "../src/client.js";
import { DEFAULT_POLL_TIMEOUT_SECONDS, polling } from "../src/polling.js";

// An unset timeoutSeconds must not become short polling: the server's own
// default is 0 (answer at once), so forwarding it would make the loop ask
// again with no pause. The runtime fills in DEFAULT_POLL_TIMEOUT_SECONDS; an
// explicit value, 0 included, is the author's choice and is left alone.
async function timeoutSent(timeoutSeconds: number | undefined): Promise<number> {
  const controller = new AbortController();
  let sent = -1;
  const fetchStub: typeof fetch = async (_url, init) => {
    sent = (JSON.parse(String(init?.body)) as { timeout: number }).timeout;
    controller.abort(); // one request is enough; ends the loop
    return new Response(JSON.stringify({ ok: true, result: [] }), { status: 200 });
  };
  const client = new ChaskyBotClient({ token: "t", baseUrl: "https://example.test/api/v1", fetch: fetchStub });
  await polling({ timeoutSeconds }).run({
    client,
    onUpdate: async () => {},
    onError: () => {},
    onFatal: () => {},
    signal: controller.signal,
  });
  return sent;
}

assert.equal(await timeoutSent(undefined), DEFAULT_POLL_TIMEOUT_SECONDS);
assert.equal(await timeoutSent(10), 10);
assert.equal(await timeoutSent(0), 0);
console.log("polling default timeout: ok");
