"""The bot's command menu: validating it, and refusing what the server would (G19)."""

from __future__ import annotations

import re
from typing import Any, NoReturn, Sequence

from .errors import UsageError
from .types import BotCommand, BotCommandScope

#: The server's limits for the command menu.
MAX_BOT_COMMANDS = 100
MAX_COMMAND_NAME_LENGTH = 32
MAX_COMMAND_DESCRIPTION_CHARACTERS = 256
#: Bytes of every name and trimmed description of the list, added up.
MAX_COMMANDS_BYTES = 32 * 1024

#: Codes the server answers to a menu it refuses. The SDK refuses the same
#: menus first, with a ``UsageError`` that starts with the code.
COMMANDS_INVALID = "COMMANDS_INVALID"
COMMAND_NAME_INVALID = "COMMAND_NAME_INVALID"
COMMAND_DUPLICATED = "COMMAND_DUPLICATED"
SCOPE_NOT_SUPPORTED = "SCOPE_NOT_SUPPORTED"
LANGUAGE_CODE_NOT_SUPPORTED = "LANGUAGE_CODE_NOT_SUPPORTED"

# fullmatch with an explicit ASCII class and no `$`: `$` would also accept a
# trailing newline, and \w would accept non-ASCII letters.
_COMMAND_NAME = re.compile(r"[a-z0-9_]{1,32}", re.ASCII)


def validate_commands(commands: Sequence[BotCommand]) -> None:
    """Refuse, before any request, a list the server would answer 400 to.

    In the server's own order and with its code: COMMANDS_INVALID for the shape
    (more than 100, a description that is empty after trimming spaces, over 256
    characters or with a control character, or over 32 KB in all),
    COMMAND_NAME_INVALID for a name outside ``[a-z0-9_]{1,32}``, and
    COMMAND_DUPLICATED for a name used twice. Only the first problem is named,
    as the server does.

    The name is never normalised: ``/menu`` and ``Menu`` are refused, not
    fixed, so the author knows exactly what the server stores.
    """
    if not isinstance(commands, (list, tuple)):
        _invalid(COMMANDS_INVALID, "commands is a list; pass [] to clear the menu")
    if len(commands) > MAX_BOT_COMMANDS:
        _invalid(COMMANDS_INVALID, f"a menu has at most {MAX_BOT_COMMANDS} commands, got {len(commands)}")
    total = 0
    for item in commands:
        command, description = item.command, item.description
        if not isinstance(command, str) or not isinstance(description, str):
            _invalid(COMMANDS_INVALID, "each command has a command and a description, both strings")
        # Checked before trimming: a line break at the edge is still the
        # author's mistake, and the server refuses it too.
        if any(ord(char) <= 0x1F or ord(char) == 0x7F for char in description):
            _invalid(COMMANDS_INVALID, f"the description of {command!r} has a line break or a control character")
        # The server trims Unicode spaces and counts code points; so does str.
        trimmed = description.strip()
        if not 1 <= len(trimmed) <= MAX_COMMAND_DESCRIPTION_CHARACTERS:
            _invalid(
                COMMANDS_INVALID,
                f"the description of {command!r} has {len(trimmed)} characters; "
                f"it needs 1 to {MAX_COMMAND_DESCRIPTION_CHARACTERS}",
            )
        total += _utf8_length(command) + _utf8_length(trimmed)
    if total > MAX_COMMANDS_BYTES:
        _invalid(COMMANDS_INVALID, f"the list is {total} bytes; the limit is {MAX_COMMANDS_BYTES}")
    for item in commands:
        if _COMMAND_NAME.fullmatch(item.command) is None:
            _invalid(COMMAND_NAME_INVALID, f"{item.command!r} must match [a-z0-9_]{{1,32}}, without the slash")
    seen: set[str] = set()
    for item in commands:
        if item.command in seen:
            _invalid(COMMAND_DUPLICATED, f"{item.command!r} appears more than once")
        seen.add(item.command)


def validate_command_context(scope: BotCommandScope | None, language_code: str | None) -> None:
    """``scope`` and ``language_code`` are reserved: only the default is accepted.

    Anything else is refused rather than dropped, so the author never believes
    they declared a per-chat or per-language list when they replaced the
    general one.
    """
    if scope is not None and scope.type != "default":
        _invalid(SCOPE_NOT_SUPPORTED, f'only the scope {{"type": "default"}} is supported, got {scope.type!r}')
    if language_code:
        _invalid(LANGUAGE_CODE_NOT_SUPPORTED, f"only the default language is supported, got {language_code!r}")


def command_context_body(scope: BotCommandScope | None, language_code: str | None) -> dict[str, Any]:
    """The fields the three methods share, only when set: a null is refused (M1)."""
    body: dict[str, Any] = {}
    if scope is not None:
        body["scope"] = {"type": scope.type}
    if language_code:
        body["language_code"] = language_code
    return body


def _utf8_length(text: str) -> int:
    # A lone surrogate has no UTF-8 form; it counts as the one byte it is
    # replaced by rather than crashing the validation.
    return len(text.encode("utf-8", errors="replace"))


def _invalid(code: str, why: str) -> NoReturn:
    raise UsageError(f"{code}: {why}")
