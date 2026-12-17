"""Token redaction (G5).

Not a logging convenience but a correctness requirement: the token travels in
the URL path, so an HTTP client embeds it in its own exceptions. A plain
"connection refused" is enough to write the credential into a log, and the
caller cannot defend against that because they do not know the exception has a
URL inside.

Everything this package raises has been through here.
"""

from __future__ import annotations

import re

REDACTED = "<REDACTED>"

#: Starts every organization bot's token. The server sends a path segment to
#: the organization-bot resolver only when it starts with this.
SMITH_TOKEN_PREFIX = "bsmt1_"


def token_segment(token: str) -> str:
    """The path segment the token travels as.

    A personal token goes after ``bot``; an organization bot's token goes as it
    is. Prefixing the second one reads as a malformed personal token on the
    server and the bot never connects.
    """
    return token if token.startswith(SMITH_TOKEN_PREFIX) else f"bot{token}"


#: Catch a token other than the configured one, e.g. after a rotation.
_BOT_PATH = re.compile(r"/bot[^/\s]+")
#: An organization bot's segment has no ``bot`` prefix.
_SMITH_PATH = re.compile(r"/bsmt1_[^/\s]+", re.IGNORECASE)


def redact_text(text: str, token: str) -> str:
    if token:
        text = text.replace(token, REDACTED)
    text = _SMITH_PATH.sub(f"/{SMITH_TOKEN_PREFIX}{REDACTED}", text)
    return _BOT_PATH.sub(f"/bot{REDACTED}", text)


def redact_exception(error: BaseException, token: str) -> str:
    """Render an exception's message safely, following ``__cause__``.

    The cause chain is walked because that is where an HTTP library keeps the
    real network error, and therefore where the URL usually is. The original
    exception is never mutated: it may be shared, and mutating it would be a
    side effect on someone else's object.
    """
    parts: list[str] = []
    seen: set[int] = set()
    current: BaseException | None = error
    while current is not None and id(current) not in seen:
        seen.add(id(current))
        rendered = str(current) or type(current).__name__
        parts.append(redact_text(rendered, token))
        current = current.__cause__ or current.__context__
    return ": ".join(parts)
