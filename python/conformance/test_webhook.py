"""Reading a webhook delivery (§11): parse_update and verify_webhook_secret."""

from __future__ import annotations

import json
import unittest
from datetime import datetime, timezone

from chasky_botsmith import (
    WEBHOOK_SECRET_HEADER,
    UsageError,
    parse_update,
    verify_webhook_secret,
)

# A delivery is one update in the shape of one getUpdates element:
# message.date is Unix seconds, a number.
BODY = {
    "update_id": 41,
    "message": {
        "message_id": "m41",
        "from": {"id": "u1", "name": "Ana", "is_bot": False},
        "chat": {"id": "atria:ch:6f1d2c9e-3b7a-4c55-9a10-0d2f4b8e7a11", "type": "group", "title": "Ops"},
        "date": 1795800089,
        "text": "hola",
    },
}


class ParseUpdateTest(unittest.TestCase):
    def test_every_body_form_maps_like_the_poll(self) -> None:
        text = json.dumps(BODY)
        for form in (text, text.encode(), dict(BODY)):
            with self.subTest(form=type(form).__name__):
                update = parse_update(form)
                self.assertEqual(update.update_id, 41)
                assert update.message is not None
                self.assertEqual(update.message.text, "hola")
                self.assertEqual(
                    update.message.date, datetime.fromtimestamp(1795800089, tz=timezone.utc)
                )
                self.assertEqual(
                    update.message.chat.id, "atria:ch:6f1d2c9e-3b7a-4c55-9a10-0d2f4b8e7a11"
                )
                self.assertIs(update.message.from_user.is_bot, False)
                self.assertEqual(update.raw, BODY)

    def test_what_is_not_an_update_is_refused(self) -> None:
        with self.assertRaises(UsageError):
            parse_update("not json")
        with self.assertRaises(UsageError):
            parse_update({"message": {}})


class VerifyWebhookSecretTest(unittest.TestCase):
    def test_matches_in_any_header_case(self) -> None:
        self.assertEqual(WEBHOOK_SECRET_HEADER, "X-Chasky-Bot-Api-Secret-Token")
        self.assertTrue(verify_webhook_secret({"x-chasky-bot-api-secret-token": "s3cret"}, "s3cret"))
        self.assertTrue(verify_webhook_secret({WEBHOOK_SECRET_HEADER: "s3cret"}, "s3cret"))

    def test_refuses_a_wrong_missing_or_empty_secret(self) -> None:
        header = {"X-Chasky-Bot-Api-Secret-Token": "s3cret"}
        self.assertFalse(verify_webhook_secret({"X-Chasky-Bot-Api-Secret-Token": "other"}, "s3cret"))
        self.assertFalse(verify_webhook_secret({"X-Chasky-Bot-Api-Secret-Token": "s3cret-and-more"}, "s3cret"))
        self.assertFalse(verify_webhook_secret({}, "s3cret"))
        # An unset secret must never accept an unsigned request.
        self.assertFalse(verify_webhook_secret(header, ""))
        self.assertFalse(verify_webhook_secret({}, ""))


if __name__ == "__main__":
    unittest.main()
