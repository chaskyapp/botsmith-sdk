"""Management errors, deliberately distinct from the runtime's."""

from __future__ import annotations

from typing import Any, Literal, NewType

#: A developer's own administration credential, deliberately not a plain ``str``.
#:
#: A leaked bot token lets someone post as that one bot. A leaked key lets them
#: administer every bot you own: create them, rotate their tokens, point their
#: webhooks at their own server. They are not the same incident, and a distinct
#: type keeps them from being passed to the same places — a type checker rejects
#: a bare string, and ``as_developer_key(...)`` reads wrong wherever it does not
#: belong.
DeveloperKey = NewType("DeveloperKey", str)


def as_developer_key(value: str) -> DeveloperKey:
    """Acknowledge a value as a developer key.

    The prefix is checked here and not only by the server so that pasting the
    wrong secret fails where the mistake was made, naming what is wrong, instead
    of arriving as an anonymous 401 on the first call.
    """
    if not value:
        raise ValueError("the developer key must not be empty")
    if not value.startswith("sk_"):
        raise ValueError("a developer key starts with sk_")
    return DeveloperKey(value)

AdminCode = Literal[
    "INVALID_INPUT",
    "UNAUTHORIZED",
    "FORBIDDEN",
    "NOT_FOUND",
    "STALE_STATE",
    "QUOTA_EXCEEDED",
    "TOO_MANY_ATTEMPTS",
    "UNAVAILABLE",
    "RECOVERY_REQUIRED",
    # rebind with a developer key that names another key as ``to``. A 403 that
    # is NOT lost access: the request is wrong.
    "WEBHOOK_KEY_MISMATCH",
    # rebind with ``from_`` equal to ``to``.
    "WEBHOOK_KEY_SAME",
    # The preview does not resolve to a key of the caller.
    "WEBHOOK_KEY_NOT_FOUND",
    # rebind from a session without ``to``. A developer key never gets it.
    "WEBHOOK_KEY_REQUIRED",
    # The target key was revoked while rebind moved webhooks onto it; see
    # AdminError.result.
    "WEBHOOK_KEY_REVOKED",
    "UNKNOWN",
]

_STATUS_TO_CODE: dict[int, AdminCode] = {
    400: "INVALID_INPUT",
    401: "UNAUTHORIZED",
    403: "FORBIDDEN",
    404: "NOT_FOUND",
    409: "STALE_STATE",
    422: "QUOTA_EXCEEDED",
    429: "TOO_MANY_ATTEMPTS",
    503: "UNAVAILABLE",
}


class AdminError(Exception):
    def __init__(self, code: AdminCode, status: int, method: str, result: Any = None) -> None:
        super().__init__(f"{method} failed: {code}")
        self.code = code
        self.status = status
        self.method = method
        #: What a ``rebind`` moved before it failed — a ``RebindResult``. Set
        #: only on ``WEBHOOK_KEY_REVOKED``: the target key was revoked mid-call,
        #: so these webhooks ARE bound to it now and the server suspends them
        #: within seconds. Move them again to a live key, then reactivate them.
        self.result = result

    @property
    def retryable(self) -> bool:
        """Whether re-reading the current revision and resending is right.

        STALE_STATE is the point of the dialogue's optimistic concurrency:
        someone advanced it, so read ``dialogue()`` again and resend with the
        revision just seen.
        """
        return self.code in ("STALE_STATE", "UNAVAILABLE")

    @property
    def access_lost(self) -> bool:
        """Whether administration is actually gone.

        QUOTA_EXCEEDED and TOO_MANY_ATTEMPTS are deliberately NOT FORBIDDEN on
        the server. Its own comment explains why: a caller treats 403 as "your
        administration was revoked" and tears the session down, while a quota
        reached is normal and recoverable. Reporting either as lost access lies
        about what happened.
        """
        return self.code in ("UNAUTHORIZED", "FORBIDDEN")


class AdminTransportError(Exception):
    """The request never produced an envelope."""


def code_for(envelope_code: object, status: int) -> AdminCode:
    """Prefer the envelope's code; fall back to the status."""
    if isinstance(envelope_code, str) and envelope_code:
        return envelope_code  # type: ignore[return-value]
    return _STATUS_TO_CODE.get(status, "UNKNOWN")
