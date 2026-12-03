"""Inline keyboards: building them, and refusing what the server would (G18)."""

from __future__ import annotations

from typing import Iterable, NoReturn
from urllib.parse import urlsplit

from .errors import UsageError
from .types import InlineKeyboardButton, InlineKeyboardMarkup

#: The server's limits for an inline keyboard.
MAX_KEYBOARD_ROWS = 10
MAX_KEYBOARD_BUTTONS_PER_ROW = 8
MAX_KEYBOARD_BUTTONS = 50
MAX_BUTTON_TEXT_CHARACTERS = 64
MAX_CALLBACK_DATA_BYTES = 64
MAX_BUTTON_URL_BYTES = 2048

#: Codes the server answers to a keyboard it refuses. The SDK refuses the same
#: keyboards first, with a ``UsageError`` that starts with the code.
REPLY_MARKUP_INVALID = "REPLY_MARKUP_INVALID"
CALLBACK_DATA_TOO_LONG = "CALLBACK_DATA_TOO_LONG"
BUTTON_URL_INVALID = "BUTTON_URL_INVALID"


def callback_button(text: str, data: str) -> InlineKeyboardButton:
    """A button whose tap reaches the bot as a callback query carrying ``data``."""
    return InlineKeyboardButton(text=text, callback_data=data)


def url_button(text: str, url: str) -> InlineKeyboardButton:
    """A button that opens an https link. The bot is not told about the tap."""
    return InlineKeyboardButton(text=text, url=url)


def inline_keyboard(*rows: Iterable[InlineKeyboardButton]) -> InlineKeyboardMarkup:
    """Build a keyboard from its rows, top to bottom::

        inline_keyboard(
            [callback_button("Yes", "vote:yes"), callback_button("No", "vote:no")],
            [url_button("Results", "https://example.com/poll")],
        )

    Raises ``UsageError``, naming the server's code, when the server would
    refuse it (see ``validate_keyboard``).
    """
    markup = InlineKeyboardMarkup(inline_keyboard=tuple(tuple(row) for row in rows))
    validate_keyboard(markup)
    return markup


def validate_keyboard(markup: InlineKeyboardMarkup) -> None:
    """Refuse, before any request, a keyboard the server would answer 400 to.

    In the server's own order and with its code: REPLY_MARKUP_INVALID for the
    shape (rows, buttons, text, exactly one of ``callback_data`` and ``url``),
    CALLBACK_DATA_TOO_LONG for data over 64 bytes, BUTTON_URL_INVALID for a url
    that is not absolute https with a host and no credentials.
    """
    rows = markup.inline_keyboard
    if not rows or len(rows) > MAX_KEYBOARD_ROWS:
        _invalid(REPLY_MARKUP_INVALID, f"a keyboard has 1 to {MAX_KEYBOARD_ROWS} rows")
    total = 0
    for row in rows:
        if not row or len(row) > MAX_KEYBOARD_BUTTONS_PER_ROW:
            _invalid(REPLY_MARKUP_INVALID, f"a row has 1 to {MAX_KEYBOARD_BUTTONS_PER_ROW} buttons")
        total += len(row)
        if total > MAX_KEYBOARD_BUTTONS:
            _invalid(REPLY_MARKUP_INVALID, f"a keyboard has at most {MAX_KEYBOARD_BUTTONS} buttons")
        for button in row:
            _validate_button(button)


def _validate_button(button: InlineKeyboardButton) -> None:
    # Python's str counts code points, as the server does.
    text = button.text.strip()
    if not text or len(text) > MAX_BUTTON_TEXT_CHARACTERS:
        _invalid(REPLY_MARKUP_INVALID, f"a button's text has 1 to {MAX_BUTTON_TEXT_CHARACTERS} characters")
    # An empty value counts as absent, as on the server.
    if bool(button.callback_data) == bool(button.url):
        _invalid(REPLY_MARKUP_INVALID, f"button {button.text!r} needs exactly one of callback_data and url")
    if button.callback_data:
        size = len(button.callback_data.encode("utf-8"))
        if size > MAX_CALLBACK_DATA_BYTES:
            _invalid(CALLBACK_DATA_TOO_LONG, f"callback_data is {size} bytes; the limit is {MAX_CALLBACK_DATA_BYTES}")
        return
    _validate_url(button.url)


def _validate_url(raw: str) -> None:
    if len(raw.encode("utf-8")) > MAX_BUTTON_URL_BYTES:
        _invalid(BUTTON_URL_INVALID, f"a button's url has at most {MAX_BUTTON_URL_BYTES} bytes")
    try:
        parts = urlsplit(raw)
        hostname = parts.hostname
    except ValueError:
        _invalid(BUTTON_URL_INVALID, f"{raw!r} is not a url")
    if parts.scheme != "https" or not parts.netloc or not hostname or "@" in parts.netloc:
        _invalid(BUTTON_URL_INVALID, f"{raw!r} must be https, with a host and no user or password")


def _invalid(code: str, why: str) -> NoReturn:
    raise UsageError(f"{code}: {why}")
