"""The server's rules for a keyboard (BK1 of botapi-botones), checked locally
so a refused keyboard never costs a request (G18). The conformance cases pin
the callback_data boundary; this file pins the rest of the table."""

from __future__ import annotations

import json
import unittest

import httpx

from chasky_botsmith import (
    BUTTON_URL_INVALID,
    CALLBACK_DATA_TOO_LONG,
    REPLY_MARKUP_INVALID,
    Client,
    InlineKeyboardButton,
    InlineKeyboardMarkup,
    InputFile,
    UsageError,
    callback_button,
    inline_keyboard,
    url_button,
    validate_keyboard,
)

YES = callback_button("Yes", "vote:yes")


def _row(n: int) -> list[InlineKeyboardButton]:
    return [callback_button(f"b{i}", f"d{i}") for i in range(n)]


def _markup(*rows: list[InlineKeyboardButton]) -> InlineKeyboardMarkup:
    return InlineKeyboardMarkup(inline_keyboard=tuple(tuple(r) for r in rows))


class KeyboardTest(unittest.TestCase):
    def assert_refused(self, markup: InlineKeyboardMarkup, code: str) -> None:
        with self.assertRaises(UsageError) as raised:
            validate_keyboard(markup)
        self.assertTrue(str(raised.exception).startswith(f"{code}:"), str(raised.exception))

    def test_shape_is_reply_markup_invalid(self) -> None:
        for markup in [
            _markup(),
            _markup([]),
            _markup(*([YES] for _ in range(11))),
            _markup(_row(9)),
            _markup(*(_row(8) for _ in range(6)), _row(3)),
            _markup([callback_button("   ", "x")]),
            _markup([callback_button("é" * 65, "x")]),
            _markup([InlineKeyboardButton(text="both", callback_data="x", url="https://a.b")]),
            _markup([InlineKeyboardButton(text="neither")]),
        ]:
            with self.subTest(markup=markup):
                self.assert_refused(markup, REPLY_MARKUP_INVALID)

    def test_callback_data_is_counted_in_bytes(self) -> None:
        self.assert_refused(_markup([callback_button("Yes", "é" * 33)]), CALLBACK_DATA_TOO_LONG)

    def test_url_must_be_https_with_a_host_and_no_credentials(self) -> None:
        for url in [
            "http://example.com",
            "javascript:alert(1)",
            "tel:+15551234",
            "chasky://chat",
            "https://",
            "/relative",
            "https://user:pw@example.com",
            "https://user@example.com",
            "https://example.com/" + "a" * 2048,
        ]:
            with self.subTest(url=url):
                self.assert_refused(_markup([url_button("Link", url)]), BUTTON_URL_INVALID)

    def test_every_limit_is_inclusive(self) -> None:
        validate_keyboard(_markup(*(_row(8) for _ in range(5)), _row(6), [YES], [YES], [YES], [YES]))
        validate_keyboard(
            _markup([callback_button("👍" * 64, "x" * 64), url_button("Docs", "https://example.com/a?b=c#d")])
        )
        with self.assertRaises(UsageError):
            inline_keyboard([])


class SendDocumentKeyboardTest(unittest.IsolatedAsyncioTestCase):
    async def test_keyboard_travels_as_a_json_text_field(self) -> None:
        bodies: list[bytes] = []

        def handler(request: httpx.Request) -> httpx.Response:
            bodies.append(request.read())
            result = {"message_id": "m1", "chat": {"id": "c1", "type": "private"}, "date": 1, "text": ""}
            return httpx.Response(200, json={"ok": True, "result": result})

        client = Client(
            "t", base_url="https://example.test/api/v1", http=httpx.AsyncClient(transport=httpx.MockTransport(handler))
        )
        document = InputFile.from_bytes(b"\x01\x02\x03", "a.bin")
        await client.send_document(chat_id="c1", document=document, reply_markup=inline_keyboard([YES]))
        expected = json.dumps({"inline_keyboard": [[{"text": "Yes", "callback_data": "vote:yes"}]]}, separators=(",", ":"))
        self.assertIn(f'name="reply_markup"\r\n\r\n{expected}\r\n'.encode(), bodies[0])

        with self.assertRaisesRegex(UsageError, BUTTON_URL_INVALID):
            await client.send_document(
                chat_id="c1", document=document, reply_markup=_markup([url_button("Link", "http://x.y")])
            )
        with self.assertRaisesRegex(UsageError, "TEXT_TOO_LONG"):
            await client.answer_callback_query(callback_query_id="cq", text="x" * 201)
        self.assertEqual(len(bodies), 1)
        await client.aclose()


class EditRefusalTest(unittest.IsolatedAsyncioTestCase):
    async def test_edits_refuse_before_any_request(self) -> None:
        bodies: list[bytes] = []

        def handler(request: httpx.Request) -> httpx.Response:
            bodies.append(request.read())
            result = {"message_id": "m1", "chat": {"id": "c1", "type": "private"}, "date": 1, "text": "x"}
            return httpx.Response(200, json={"ok": True, "result": result})

        client = Client(
            "t", base_url="https://example.test/api/v1", http=httpx.AsyncClient(transport=httpx.MockTransport(handler))
        )
        with self.assertRaises(UsageError):
            await client.edit_message_text(chat_id="c1", message_id="m1", text="")
        with self.assertRaisesRegex(UsageError, REPLY_MARKUP_INVALID):
            await client.edit_message_text(chat_id="c1", message_id="m1", text="x", reply_markup=_markup())
        with self.assertRaisesRegex(UsageError, BUTTON_URL_INVALID):
            await client.edit_message_reply_markup(
                chat_id="c1", message_id="m1", reply_markup=_markup([url_button("Link", "http://x.y")])
            )
        self.assertEqual(bodies, [])

        # A removal is the missing field, not a refusal.
        await client.edit_message_reply_markup(chat_id="c1", message_id="m1")
        self.assertEqual(json.loads(bodies[0]), {"chat_id": "c1", "message_id": "m1"})
        await client.aclose()


if __name__ == "__main__":
    unittest.main()
