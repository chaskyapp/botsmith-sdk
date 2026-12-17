"""The key a reaction travels as (G17)."""

from __future__ import annotations

import re

from .errors import UsageError
from .redact import SMITH_TOKEN_PREFIX

#: The server's ceiling on code points in one reaction key.
MAX_REACTION_CODE_POINTS = 16

#: One canonical piece: ``0x``, then 1 to 6 upper-case hex digits, no leading zero.
_PIECE = "0x[1-9A-F][0-9A-F]{0,5}"
# fullmatch with [ ] and no `$`: `$` would also accept a trailing newline.
_CANONICAL_KEY = re.compile(f"{_PIECE}( {_PIECE})*")

#: Unicode's Bidi_Control set: they reorder the text around the chip.
_BIDI_CONTROLS = frozenset(
    {0x061C, 0x200E, 0x200F, 0x202A, 0x202B, 0x202C, 0x202D, 0x202E, 0x2066, 0x2067, 0x2068, 0x2069}
)


def reaction_key(reaction: str) -> str:
    """Turn an emoji into the key reactions travel as (G17).

    Each code point becomes ``0x`` and upper-case hex without padding, joined
    by one space: ``"👍🏽"`` is ``"0x1F44D 0x1F3FD"`` and ``"❤️"`` is
    ``"0x2764 0xFE0F"``.

    A canonical key is returned as is, so a key can be passed where an emoji is
    expected. Anything else starting with ``0x`` looks like a key and is not
    one: it is refused instead of being read as text, which would react with
    the characters ``0x1f44d`` rather than a thumbs up. The empty string stays
    empty: it removes the bot's reaction.

    Raises ``UsageError`` starting with ``INVALID_CODE_POINT:``, before any
    request, for exactly what the server refuses: more than 16 code points, a
    control character, a bidirectional control or a lone surrogate.
    """
    if reaction == "":
        return ""
    if reaction[:2].lower() == "0x":
        if _CANONICAL_KEY.fullmatch(reaction) is None:
            _invalid(
                reaction,
                "a key must be 0x and upper-case hex without leading zeros, joined by one space",
            )
        points = [int(piece[2:], 16) for piece in reaction.split(" ")]
    else:
        # A str iterates code points, so a surrogate pair is already one emoji.
        points = [ord(char) for char in reaction]
    if len(points) > MAX_REACTION_CODE_POINTS:
        _invalid(reaction, f"at most {MAX_REACTION_CODE_POINTS} code points, got {len(points)}")
    for point in points:
        # A lone surrogate can exist in a Python str; it has no UTF-8 form.
        if point > 0x10FFFF or 0xD800 <= point <= 0xDFFF:
            _invalid(reaction, "not a Unicode scalar value")
        if point < 0x20 or point in _BIDI_CONTROLS:
            _invalid(reaction, "control characters are not part of any emoji")
    return " ".join(f"0x{point:X}" for point in points)


def reaction_for(token: str, reaction: str) -> str:
    """What a reaction travels as for this token (G17).

    A personal bot sends the code-point key. An organization bot's server
    validates a real emoji and rejects a ``0x`` key, so it sends the emoji: what
    the author wrote, or the one a canonical key names. Both go through
    ``reaction_key`` first, so what is refused for one kind is refused for the
    other.
    """
    key = reaction_key(reaction)
    if not token.startswith(SMITH_TOKEN_PREFIX) or key == "":
        return key
    return "".join(chr(int(piece[2:], 16)) for piece in key.split(" "))


def _invalid(reaction: str, why: str) -> None:
    raise UsageError(f"INVALID_CODE_POINT: {ascii(reaction)} is not a reaction ({why})")
