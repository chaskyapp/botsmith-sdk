"""An organization bot's token travels as its own path segment (G5).

The server sends a segment to the organization-bot resolver only when it starts
with ``bsmt1_``; a personal token keeps the ``bot`` prefix."""

from __future__ import annotations

import unittest

import httpx

from chasky_botsmith import Client
from chasky_botsmith.files import InputFile
from chasky_botsmith import (
    CHAT_ID_INVALID,
    INBOX_ID_REQUIRED,
    MAILDESK_REPLY_IDEMPOTENCY_CONFLICT,
    METHOD_NOT_SUPPORTED_FOR_SMITH,
    METHOD_NOT_SUPPORTED_ON_SURFACE,
    SMITH_ARCHIVED,
    SMITH_CAPABILITY_NOT_GRANTED,
    SMITH_FIND_CHATS_RATE_LIMITED,
    SMITH_LOOP_PAUSED,
    SMITHS_DISABLED,
    SMITHS_EXTERNAL_DISABLED,
    SMITHS_NOT_AVAILABLE,
)
from chasky_botsmith.errors import APIError, UsageError, classify
from chasky_botsmith.reactions import reaction_for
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

    def test_reaction_form_depends_on_the_kind_of_bot(self) -> None:
        # An organization bot's server takes the emoji and rejects a 0x key
        # (G17); a personal bot's takes the key.
        thumbs = "👍🏽"
        self.assertEqual(reaction_for(SMITH, thumbs), thumbs)
        self.assertEqual(reaction_for(SMITH, "0x1F44D 0x1F3FD"), thumbs)
        self.assertEqual(reaction_for(SMITH, "0x2764 0xFE0F"), "❤️")
        self.assertEqual(reaction_for(SMITH, ""), "")
        self.assertEqual(reaction_for("bot:b1:00", thumbs), "0x1F44D 0x1F3FD")
        self.assertEqual(reaction_for("bot:b1:00", "0x1F44D"), "0x1F44D")
        for bad in ("0x1f44d", "\u202e", "a" * 17):
            with self.assertRaisesRegex(UsageError, "INVALID_CODE_POINT"):
                reaction_for(SMITH, bad)

    async def test_origin_update_id_goes_out_only_when_set(self) -> None:
        # A number in JSON and a text field in the form; anything but a positive
        # integer is refused before any request.
        bodies: list[bytes] = []

        def handler(request: httpx.Request) -> httpx.Response:
            bodies.append(request.read())
            return httpx.Response(200, json={"ok": True, "result": {"message_id": "m1", "chat": {"id": "x", "type": "group"}}})

        http = httpx.AsyncClient(transport=httpx.MockTransport(handler))
        client = Client(SMITH, base_url="https://example.test/api/v1", http=http)
        await client.send_message(chat_id="inbox:conv:c1", text="hi", origin_update_id=9007199254740993)
        await client.send_message(chat_id="inbox:conv:c1", text="hi")
        await client.send_message(chat_id="inbox:conv:c1", text="hi", origin_update_id=0)
        await client.set_message_reaction(chat_id="inbox:conv:c1", message_id="m1", reaction="👍", origin_update_id=7)
        await client.set_message_reaction(chat_id="inbox:conv:c1", message_id="m1", reaction="0x1F44D")
        await client.send_document(
            chat_id="inbox:conv:c1", document=InputFile.from_bytes(b"x", "a.txt"), origin_update_id=11
        )
        self.assertEqual(len(bodies), 6)
        self.assertIn(b'"origin_update_id":9007199254740993', bodies[0].replace(b" ", b""))
        self.assertNotIn(b"origin_update_id", bodies[1])
        self.assertNotIn(b"origin_update_id", bodies[2])
        self.assertIn(b'"origin_update_id":7', bodies[3].replace(b" ", b""))
        self.assertIn("👍".encode(), bodies[3])
        self.assertNotIn(b"origin_update_id", bodies[4])
        self.assertIn("👍".encode(), bodies[4])
        self.assertIn(b'name="origin_update_id"\r\n\r\n11\r\n', bodies[5])

        for bad in (-1, 1.5, True, "5"):
            with self.assertRaisesRegex(UsageError, "origin_update_id"):
                await client.send_message(chat_id="x", text="hi", origin_update_id=bad)  # type: ignore[arg-type]
            with self.assertRaisesRegex(UsageError, "origin_update_id"):
                await client.set_message_reaction(chat_id="x", message_id="m", reaction="👍", origin_update_id=bad)  # type: ignore[arg-type]
        self.assertEqual(len(bodies), 6, "a refused origin_update_id spends no request")

    def test_smith_errors_are_business_errors(self) -> None:
        # Never retried and never stops the bot (G7, section 10.2).
        for code, description in (
            (400, CHAT_ID_INVALID),
            (400, METHOD_NOT_SUPPORTED_ON_SURFACE),
            (400, METHOD_NOT_SUPPORTED_FOR_SMITH),
            (403, SMITH_CAPABILITY_NOT_GRANTED),
            (403, SMITH_LOOP_PAUSED),
            (403, SMITHS_DISABLED),
            (403, SMITHS_NOT_AVAILABLE),
            (403, SMITHS_EXTERNAL_DISABLED),
            (400, SMITH_ARCHIVED),
            (400, INBOX_ID_REQUIRED),
            (409, MAILDESK_REPLY_IDEMPOTENCY_CONFLICT),
        ):
            self.assertEqual(classify(APIError(code, description, "send_message"), "call"), "business", description)
        self.assertEqual(SMITH_LOOP_PAUSED, "SMITH_LOOP_PAUSED")
        # The search limit is a 429: transient like any, waited out by its retry_after.
        limited = APIError(429, SMITH_FIND_CHATS_RATE_LIMITED, "find_chats", retry_after=1.0)
        self.assertEqual(classify(limited, "call"), "transient")
        self.assertEqual(INBOX_ID_REQUIRED, "INBOX_ID_REQUIRED")
        self.assertEqual(SMITH_FIND_CHATS_RATE_LIMITED, "SMITH_FIND_CHATS_RATE_LIMITED")
        self.assertEqual(MAILDESK_REPLY_IDEMPOTENCY_CONFLICT, "MAILDESK_REPLY_IDEMPOTENCY_CONFLICT")

    async def test_notes_and_search_refuse_locally_and_omit_what_is_not_given(self) -> None:
        bodies: list[bytes] = []

        def handler(request: httpx.Request) -> httpx.Response:
            bodies.append(request.read())
            return httpx.Response(200, json={"ok": True, "result": {"message_id": "m1", "chat": {"id": "x", "type": "group"}}})

        http = httpx.AsyncClient(transport=httpx.MockTransport(handler))
        client = Client(SMITH, base_url="https://example.test/api/v1", http=http)
        with self.assertRaisesRegex(UsageError, "non-empty text"):
            await client.send_note(chat_id="inbox:thread:t", text="")
        with self.assertRaisesRegex(UsageError, "origin_update_id"):
            await client.send_note(chat_id="inbox:thread:t", text="x", origin_update_id=-1)
        with self.assertRaisesRegex(UsageError, "exactly one"):
            await client.find_chats()
        with self.assertRaisesRegex(UsageError, "exactly one"):
            await client.find_chats(email="a@b.c", phone="1")
        self.assertEqual(bodies, [], "a refused note or search spends no request")

        await client.send_message(chat_id="inbox:conv:c1", text="hi", inbox_id="ib-1", lang="en")
        await client.send_message(chat_id="inbox:conv:c1", text="hi", inbox_id="", lang="")
        first, second = (b.replace(b" ", b"") for b in bodies)
        self.assertIn(b'"inbox_id":"ib-1"', first)
        self.assertIn(b'"lang":"en"', first)
        self.assertNotIn(b"inbox_id", second)
        self.assertNotIn(b"lang", second)


if __name__ == "__main__":
    unittest.main()
