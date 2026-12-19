"""Client SDK for the Chasky Bot API.

This is a port of the contract in ../docs/00-spec.md, not of the TypeScript SDK.
The guarantees (G1-G9) and delegations (L1-L5) are identical and the shared
conformance suite verifies that; the shape is Python's — asyncio, exceptions,
decorators, snake_case.

Basic use::

    bot = Bot(token=os.environ["CHASKY_BOT_TOKEN"])

    @bot.command("start")
    async def start(event: Event) -> None:
        await event.reply("Hello.")

    @bot.on_text
    async def echo(event: Event) -> None:
        await event.reply(f"You said: {event.message.text}")

    await bot.run()

Three things the contract insists on, because they are what a hand-written
client gets wrong:

* Exactly one process may poll a bot. Starting a second one evicts the first,
  which then receives 409 CONFLICT_POLLING and stops.
* The offset always advances, even past an update whose handler raised. It is a
  read cursor, not a business acknowledgement.
* The token travels in the URL path, so it leaks into transport errors. Every
  exception this package raises has been redacted first.
"""

from .bot import Bot, CallbackEvent, CallbackHandler, Event, Handler, UpdateHandler
from .client import (
    DEFAULT_BASE_URL,
    MAX_CALLBACK_ANSWER_CHARACTERS,
    MAX_HISTORY_LIMIT,
    MAX_LIMIT,
    MAX_TIMEOUT_SECONDS,
    Client,
)
from .commands import (
    MAX_BOT_COMMANDS,
    MAX_COMMAND_DESCRIPTION_CHARACTERS,
    MAX_COMMAND_NAME_LENGTH,
    MAX_COMMANDS_BYTES,
    validate_command_context,
    validate_commands,
)
from .errors import (
    BOT_NOT_A_MEMBER,
    BOT_TO_BOT_NOT_ALLOWED,
    BOT_TO_BOT_PAUSED,
    BOT_TO_BOT_UNAVAILABLE,
    CALLBACK_QUERY_ALREADY_ANSWERED,
    CALLBACK_QUERY_NOT_FOUND,
    CHAT_ID_INVALID,
    COMMAND_DUPLICATED,
    COMMAND_NAME_INVALID,
    COMMANDS_INVALID,
    INVALID_CODE_POINT,
    INBOX_ID_REQUIRED,
    LANGUAGE_CODE_NOT_SUPPORTED,
    MAILDESK_REPLY_IDEMPOTENCY_CONFLICT,
    MENTION_NOT_A_MEMBER,
    MESSAGE_CANT_BE_EDITED,
    MESSAGE_NOT_CHANGED,
    MESSAGE_NOT_FOUND,
    METHOD_NOT_SUPPORTED_FOR_SMITH,
    METHOD_NOT_SUPPORTED_ON_SURFACE,
    SCOPE_NOT_SUPPORTED,
    SMITH_ARCHIVED,
    SMITH_CAPABILITY_NOT_GRANTED,
    SMITH_FIND_CHATS_RATE_LIMITED,
    SMITH_LOOP_PAUSED,
    SMITHS_DISABLED,
    SMITHS_EXTERNAL_DISABLED,
    SMITHS_NOT_AVAILABLE,
    TOO_MANY_MENTIONS,
    TOO_MANY_REQUESTS,
    APIError,
    ChaskyError,
    DownloadError,
    TransportError,
    UsageError,
)
from .files import MAX_AUDIO_BYTES, MAX_DOCUMENT_BYTES, InputFile
from .keyboard import (
    BUTTON_URL_INVALID,
    CALLBACK_DATA_TOO_LONG,
    MAX_BUTTON_TEXT_CHARACTERS,
    MAX_BUTTON_URL_BYTES,
    MAX_CALLBACK_DATA_BYTES,
    MAX_KEYBOARD_BUTTONS,
    MAX_KEYBOARD_BUTTONS_PER_ROW,
    MAX_KEYBOARD_ROWS,
    REPLY_MARKUP_INVALID,
    callback_button,
    inline_keyboard,
    url_button,
    validate_keyboard,
)
from .polling import DEFAULT_PAUSED_RETRY, Polling, Transport
from .reactions import MAX_REACTION_CODE_POINTS, reaction_key
from .webhook import WEBHOOK_SECRET_HEADER, parse_update, verify_webhook_secret
from .types import (
    Attachment,
    Audio,
    AudioList,
    BotCommand,
    BotCommandScope,
    BotIdentity,
    BotMessage,
    CallbackQuery,
    Chat,
    ChatAction,
    ChatHistoryPage,
    ChatMemberState,
    ChatMemberUpdated,
    InlineKeyboardButton,
    InlineKeyboardMarkup,
    Mention,
    Note,
    ReplyTo,
    Update,
    User,
    WebhookInfo,
)

__all__ = [
    "DEFAULT_PAUSED_RETRY",
    "WEBHOOK_SECRET_HEADER",
    "parse_update",
    "verify_webhook_secret",
    "BUTTON_URL_INVALID",
    "CALLBACK_DATA_TOO_LONG",
    "CALLBACK_QUERY_ALREADY_ANSWERED",
    "CALLBACK_QUERY_NOT_FOUND",
    "COMMANDS_INVALID",
    "COMMAND_DUPLICATED",
    "COMMAND_NAME_INVALID",
    "LANGUAGE_CODE_NOT_SUPPORTED",
    "MAX_BOT_COMMANDS",
    "MAX_COMMANDS_BYTES",
    "MAX_COMMAND_DESCRIPTION_CHARACTERS",
    "MAX_COMMAND_NAME_LENGTH",
    "SCOPE_NOT_SUPPORTED",
    "BotCommand",
    "BotCommandScope",
    "validate_command_context",
    "validate_commands",
    "CallbackEvent",
    "CallbackHandler",
    "CallbackQuery",
    "InlineKeyboardButton",
    "InlineKeyboardMarkup",
    "MAX_BUTTON_TEXT_CHARACTERS",
    "MAX_BUTTON_URL_BYTES",
    "MAX_CALLBACK_ANSWER_CHARACTERS",
    "MAX_CALLBACK_DATA_BYTES",
    "MAX_KEYBOARD_BUTTONS",
    "MAX_KEYBOARD_BUTTONS_PER_ROW",
    "MAX_KEYBOARD_ROWS",
    "REPLY_MARKUP_INVALID",
    "callback_button",
    "inline_keyboard",
    "url_button",
    "validate_keyboard",
    "BOT_NOT_A_MEMBER",
    "BOT_TO_BOT_NOT_ALLOWED",
    "BOT_TO_BOT_PAUSED",
    "BOT_TO_BOT_UNAVAILABLE",
    "CHAT_ID_INVALID",
    "INBOX_ID_REQUIRED",
    "INVALID_CODE_POINT",
    "MAILDESK_REPLY_IDEMPOTENCY_CONFLICT",
    "SMITH_FIND_CHATS_RATE_LIMITED",
    "METHOD_NOT_SUPPORTED_FOR_SMITH",
    "METHOD_NOT_SUPPORTED_ON_SURFACE",
    "SMITH_ARCHIVED",
    "SMITH_CAPABILITY_NOT_GRANTED",
    "SMITH_LOOP_PAUSED",
    "SMITHS_DISABLED",
    "SMITHS_EXTERNAL_DISABLED",
    "SMITHS_NOT_AVAILABLE",
    "MENTION_NOT_A_MEMBER",
    "MESSAGE_CANT_BE_EDITED",
    "MESSAGE_NOT_CHANGED",
    "MESSAGE_NOT_FOUND",
    "Mention",
    "Note",
    "TOO_MANY_MENTIONS",
    "TOO_MANY_REQUESTS",
    "APIError",
    "Attachment",
    "Audio",
    "AudioList",
    "Bot",
    "BotIdentity",
    "BotMessage",
    "ChaskyError",
    "Chat",
    "ChatAction",
    "ChatHistoryPage",
    "ChatMemberState",
    "ChatMemberUpdated",
    "Client",
    "DEFAULT_BASE_URL",
    "DownloadError",
    "Event",
    "Handler",
    "InputFile",
    "MAX_AUDIO_BYTES",
    "MAX_DOCUMENT_BYTES",
    "MAX_HISTORY_LIMIT",
    "MAX_LIMIT",
    "MAX_REACTION_CODE_POINTS",
    "MAX_TIMEOUT_SECONDS",
    "Polling",
    "ReplyTo",
    "Transport",
    "TransportError",
    "Update",
    "UpdateHandler",
    "UsageError",
    "User",
    "WebhookInfo",
    "reaction_key",
]
