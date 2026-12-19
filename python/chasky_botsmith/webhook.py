"""Reading a webhook delivery (§11).

The server delivers an HTTPS POST whose body is ONE update, in exactly the shape
of one element of ``getUpdates``' result, with the secret in a header. These two
helpers are what an author's own HTTP handler needs; the SDK does not run one.
"""

from __future__ import annotations

import hmac
import json
from typing import Any, Mapping

from .errors import UsageError
from .types import Update, update_from_wire

#: The header that carries the secret token on a webhook delivery.
WEBHOOK_SECRET_HEADER = "X-Chasky-Bot-Api-Secret-Token"


def parse_update(body: bytes | str | dict[str, Any]) -> Update:
    """Read the body of a delivery into the same ``Update`` the polling loop
    hands a handler. ``raw`` is the parsed body (G10)."""
    parsed: Any = body
    if isinstance(body, (bytes, bytearray, str)):
        try:
            parsed = json.loads(body)
        except ValueError as error:
            raise UsageError("the webhook body is not JSON") from error
    if not isinstance(parsed, dict) or not isinstance(parsed.get("update_id"), int):
        raise UsageError("the webhook body is not an update: it has no integer update_id")
    return update_from_wire(parsed)


def verify_webhook_secret(headers: Mapping[str, str], secret: str) -> bool:
    """Whether the delivery carries the secret you registered, compared in
    constant time. False when the secret or the header is empty or missing: an
    unset secret must never accept an unsigned request. The header name is
    looked up without regard to case."""
    wanted = WEBHOOK_SECRET_HEADER.lower()
    got = next((value for key, value in headers.items() if key.lower() == wanted), "")
    if not secret or not got:
        return False
    return hmac.compare_digest(got.encode(), secret.encode())
