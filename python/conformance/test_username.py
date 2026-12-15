"""The person's handle inside an organization, as an organization bot sees it.

The server sends ``from.username`` only to an organization bot and only when
the person has a handle. Absent is ``None`` and ``""`` is ``""``: the SDK never
fills one in nor drops the other (G9)."""

from __future__ import annotations

import unittest

from chasky_botsmith.types import update_from_wire


class UsernameTest(unittest.TestCase):
    def test_message_and_reply_carry_the_handle_verbatim(self) -> None:
        update = update_from_wire(
            {
                "update_id": 5,
                "message": {
                    "message_id": "m5",
                    "from": {"id": "u1", "name": "Ana", "is_bot": False, "username": "Ana.Pérez"},
                    "chat": {"id": "c-group", "type": "group", "title": "Org"},
                    "date": 1795800089,
                    "text": "hola",
                    "reply_to_message": {
                        "message_id": "m4",
                        "from": {"id": "u2", "name": "Bruno", "username": ""},
                        "text": "?",
                    },
                },
            }
        )
        assert update.message is not None
        self.assertEqual(update.message.from_user.username, "Ana.Pérez")
        assert update.message.reply_to_message is not None
        self.assertEqual(update.message.reply_to_message.from_user.username, "")

    def test_absent_handle_is_none(self) -> None:
        update = update_from_wire(
            {"update_id": 6, "callback_query": {"id": "cq", "from": {"id": "u1", "name": "Ana"}, "data": "x"}}
        )
        assert update.callback_query is not None
        self.assertIsNone(update.callback_query.from_user.username)


if __name__ == "__main__":
    unittest.main()
