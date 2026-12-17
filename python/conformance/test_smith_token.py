"""An organization bot's token travels as its own path segment (G5).

The server sends a segment to the organization-bot resolver only when it starts
with ``bsmt1_``; a personal token keeps the ``bot`` prefix."""

from __future__ import annotations

import unittest

import httpx

from chasky_botsmith import Client
from chasky_botsmith.files import InputFile
from chasky_botsmith.redact import redact_text, token_segment

SMITH = "bsmt1_" + "0123456789abcdef" * 2 + "_" + ("Zz9-_Aa" * 7)[:43]


class SmithTokenTest(unittest.IsolatedAsyncioTestCase):
    def test_segment(self) -> None:
        self.assertEqual(token_segment(SMITH), SMITH)
        self.assertEqual(token_segment("bot:b1:00"), "botbot:b1:00")

    async def test_every_call_goes_to_the_token_path(self) -> None:
        paths: list[str] = []

        def handler(request: httpx.Request) -> httpx.Response:
            paths.append(request.url.path)
            return httpx.Response(
                200,
                json={"ok": True, "result": {"message_id": "m1", "chat": {"id": "atria:channel:c1", "type": "group"}}},
            )

        http = httpx.AsyncClient(transport=httpx.MockTransport(handler))
        client = Client(SMITH, base_url="https://example.test/api/v1", http=http)
        await client.send_message(chat_id="atria:channel:c1", text="hi")
        await client.send_document(chat_id="atria:channel:c1", document=InputFile.from_bytes(b"x", "a.txt"))
        self.assertEqual(paths, [f"/api/v1/{SMITH}/sendMessage", f"/api/v1/{SMITH}/sendDocument"])

    def test_redaction_covers_a_smith_segment_of_another_token(self) -> None:
        other = "bsmt1_" + "f" * 32 + "_" + "A" * 43
        for text in (f"failed: https://x/api/v1/{other}/getUpdates", f"https://x/api/v1/{other.upper()}/getUpdates"):
            self.assertNotIn("ffffffff", redact_text(text, SMITH).lower())
        self.assertNotIn("0123456789abcdef", redact_text(f"https://x/{SMITH}/y", SMITH))


if __name__ == "__main__":
    unittest.main()
