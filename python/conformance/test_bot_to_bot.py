"""The three refusals of bot-to-bot and the owner's consent (G20).

The SDK decides by code (§10.1): a 403 is never retried and a 503 is, which is
exactly what PAUSED and UNAVAILABLE need. The constants are for the author's
own handling, so a bot can tell "a person has to write first" from "nobody
allowed this"."""

from __future__ import annotations

import typing
import unittest

from chasky_botsmith import BOT_TO_BOT_NOT_ALLOWED, BOT_TO_BOT_PAUSED, BOT_TO_BOT_UNAVAILABLE
from chasky_botsmith_admin import CommandKind
from chasky_botsmith_admin.types import bot_from_wire


class BotToBotTest(unittest.TestCase):
    def test_error_descriptions(self) -> None:
        self.assertEqual(BOT_TO_BOT_NOT_ALLOWED, "BOT_TO_BOT_NOT_ALLOWED")
        self.assertEqual(BOT_TO_BOT_PAUSED, "BOT_TO_BOT_PAUSED")
        self.assertEqual(BOT_TO_BOT_UNAVAILABLE, "BOT_TO_BOT_UNAVAILABLE")

    def test_owner_view_carries_the_consent(self) -> None:
        self.assertTrue(bot_from_wire({"id": "b1", "acceptBotMessages": True}).accept_bot_messages)
        # Absent is "not consented": a bot that never chose hears no bot.
        self.assertFalse(bot_from_wire({"id": "b1"}).accept_bot_messages)

    def test_consent_commands(self) -> None:
        kinds = typing.get_args(CommandKind)
        self.assertIn("acceptbotmessages", kinds)
        self.assertIn("refusebotmessages", kinds)


if __name__ == "__main__":
    unittest.main()
