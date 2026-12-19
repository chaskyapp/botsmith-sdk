"""Exception hierarchy and the classification that drives retries (§10)."""

from __future__ import annotations

from typing import Literal


class ChaskyError(Exception):
    """Base for everything this package raises."""


class APIError(ChaskyError):
    """A failure the server described in its envelope."""

    def __init__(
        self, code: int, description: str, method: str, retry_after: float | None = None
    ) -> None:
        super().__init__(f"{method} failed: {code} {description}")
        #: The flow control. Never branch on ``description``: the server
        #: declares it readable and stable, but not enumerated.
        self.code = code
        self.description = description
        self.method = method
        #: Seconds the server asked to wait. Only on a 429 (G11).
        self.retry_after = retry_after if retry_after and retry_after > 0 else None


class TransportError(ChaskyError):
    """The request never produced an envelope: network, cancellation, bad JSON.

    The message is already redacted. ``__cause__`` still reaches the original,
    so ``isinstance(err.__cause__, asyncio.CancelledError)`` keeps working.
    """


class DownloadError(ChaskyError):
    """Downloading an attachment answered something other than 2xx.

    Not an APIError: the media store has no envelope. A 403 or 404 usually
    means the url expired, and it cannot be renewed: there is no getFile (G14).
    """

    def __init__(self, status: int, where: str) -> None:
        super().__init__(f"download of {where} failed: HTTP {status}")
        self.status = status
        #: The url without its query, which may hold a signature.
        self.url = where


class UsageError(ChaskyError):
    """Raised locally, before spending a request."""


# Descriptions the server publishes for groups and rate limits, so a bot can
# tell them apart in its own handling without typing the strings. The SDK
# itself never branches on a description; flow control is the code (§10.1).
#: 403: a group where this bot is not an active member (it was removed).
BOT_NOT_A_MEMBER = "BOT_NOT_A_MEMBER"
#: 400: a mention that is not an active person of the chat, or is a bot.
MENTION_NOT_A_MEMBER = "MENTION_NOT_A_MEMBER"
#: 400: more than 20 mentions in one message.
TOO_MANY_MENTIONS = "TOO_MANY_MENTIONS"
#: 429: wait ``retry_after`` seconds. The runtime already does (G11).
TOO_MANY_REQUESTS = "TOO_MANY_REQUESTS"
#: 404 from get_chat_history or set_message_reaction: the message does not
#: exist, was deleted, belongs to another chat, or predates the bot in a group
#: whose history mode is ``since_join``.
MESSAGE_NOT_FOUND = "MESSAGE_NOT_FOUND"
#: 400 from set_message_reaction: the reaction is not a canonical code-point
#: key. The SDK converts emoji itself and refuses a malformed key before
#: sending, with a ``UsageError`` that starts with this code (G17).
INVALID_CODE_POINT = "INVALID_CODE_POINT"
#: 400 from answer_callback_query: unknown, another bot's, or older than 15
#: minutes.
CALLBACK_QUERY_NOT_FOUND = "CALLBACK_QUERY_NOT_FOUND"
#: 400 from answer_callback_query: the tap was already answered. Never retried
#: (G18).
CALLBACK_QUERY_ALREADY_ANSWERED = "CALLBACK_QUERY_ALREADY_ANSWERED"
#: 400 from edit_message_text or edit_message_reply_markup: the text and the
#: keyboard are the ones the message already has. Never retried (G18).
MESSAGE_NOT_CHANGED = "MESSAGE_NOT_CHANGED"
#: 400 from edit_message_text: the message has attachments. Never retried
#: (G18).
MESSAGE_CANT_BE_EDITED = "MESSAGE_CANT_BE_EDITED"
#: 400 from set_my_commands: the list's shape, a description or its size is
#: outside the server's limits. Refused locally too, never retried (G19).
COMMANDS_INVALID = "COMMANDS_INVALID"
#: 400 from set_my_commands: a name outside ``[a-z0-9_]{1,32}``. Refused
#: locally too (G19).
COMMAND_NAME_INVALID = "COMMAND_NAME_INVALID"
#: 400 from set_my_commands: a name used twice. Refused locally too (G19).
COMMAND_DUPLICATED = "COMMAND_DUPLICATED"
#: 400 from the three command methods: a scope other than default. Refused
#: locally too (G19).
SCOPE_NOT_SUPPORTED = "SCOPE_NOT_SUPPORTED"
#: 400 from the three command methods: a language_code other than empty.
#: Refused locally too (G19).
LANGUAGE_CODE_NOT_SUPPORTED = "LANGUAGE_CODE_NOT_SUPPORTED"
#: 403 from send_message or send_document: a mention of a bot, or a reply to a
#: bot's message, that the group does not allow. Bot-to-bot is off, the pair
#: "listener hears this bot" is missing, or the listener's owner has not
#: consented (``accept_bot_messages``). A business error: not retried.
BOT_TO_BOT_NOT_ALLOWED = "BOT_TO_BOT_NOT_ALLOWED"
#: 403 from send_message or send_document: the group already carried 5
#: bot-to-bot messages since a person last wrote. No ``retry_after``: waiting
#: does not lift it, a person writing does. Never retried, the bot lives on (G20).
BOT_TO_BOT_PAUSED = "BOT_TO_BOT_PAUSED"
#: 503 from send_message or send_document: the server could not read the
#: group's bot-to-bot counter and refused rather than risk a loop. Nothing was
#: written; retried with the same Idempotency-Key like any 5xx (G20).
BOT_TO_BOT_UNAVAILABLE = "BOT_TO_BOT_UNAVAILABLE"
#: 400: the chat id is not an organization bot's ``<surface>:<type>:<id>``. A raw
#: id and the old ``botdm:`` form are both refused. Take the id from an update
#: and send it back as it came.
CHAT_ID_INVALID = "CHAT_ID_INVALID"
#: 400: the method is not supported on the surface the chat belongs to.
METHOD_NOT_SUPPORTED_ON_SURFACE = "METHOD_NOT_SUPPORTED_ON_SURFACE"
#: 400: the method is not supported for organization bots.
METHOD_NOT_SUPPORTED_FOR_SMITH = "METHOD_NOT_SUPPORTED_FOR_SMITH"
#: 403: the bot has not been granted the capability the call needs.
SMITH_CAPABILITY_NOT_GRANTED = "SMITH_CAPABILITY_NOT_GRANTED"
#: 403: the bot wrote five messages in a row in a chat where no member wrote. A
#: member writing releases it, and so do 24 hours. No ``retry_after``; never
#: retried, and the bot lives on.
SMITH_LOOP_PAUSED = "SMITH_LOOP_PAUSED"
#: 403: organization bots are disabled. From the poll it is a pause, not a
#: stop: the runtime keeps polling every ``paused_retry`` and reports it once
#: (§10.2). From a single call it is a business error.
SMITHS_DISABLED = "SMITHS_DISABLED"
#: 403: organization bots are not available.
SMITHS_NOT_AVAILABLE = "SMITHS_NOT_AVAILABLE"
#: 403: external organization bots are disabled.
SMITHS_EXTERNAL_DISABLED = "SMITHS_EXTERNAL_DISABLED"
#: 400: the bot is archived.
SMITH_ARCHIVED = "SMITH_ARCHIVED"
#: 400: the chat is an ``inbox:conv:`` one and the call carried no inbox id.
#: ``Event.reply`` and ``Event.note`` fill it in from the message; the client
#: does not.
INBOX_ID_REQUIRED = "INBOX_ID_REQUIRED"
#: 429: more than 30 ``find_chats`` searches a minute for one bot. It carries
#: ``retry_after``, which ``Bot.find_chats`` waits.
SMITH_FIND_CHATS_RATE_LIMITED = "SMITH_FIND_CHATS_RATE_LIMITED"
#: 409: a Maildesk reply repeated an Idempotency-Key with another text. A
#: business error, never retried; the SDK makes a new key for every logical
#: message.
MAILDESK_REPLY_IDEMPOTENCY_CONFLICT = "MAILDESK_REPLY_IDEMPOTENCY_CONFLICT"

#: ``paused`` is a ``403 SMITHS_DISABLED`` from the poll: an administrator turned
#: BotSmith off for the organization. The bot keeps polling, slowly (§10.2).
ErrorClass = Literal["terminal", "business", "transient", "paused"]
ErrorSource = Literal["poll", "call"]


def retry_delay(error: BaseException, backoff: float) -> float:
    """Seconds to wait: the backoff, or what a 429 asked for if that is longer.

    Waiting less only earns another 429 (G11).
    """
    asked = error.retry_after if isinstance(error, APIError) else None
    return backoff if asked is None else max(backoff, asked)


def classify(error: BaseException, source: ErrorSource) -> ErrorClass:
    """Decide what the SDK does with a failure (§10.2, G7).

    Classification reads the code and *which call produced it*, never the
    description. A 403 while polling means this bot is barred from polling at
    all and is terminal; a 403 from a send means that one chat is not ours and
    the bot lives on. Reading the method is both correct and immune to a
    description the server never promised to keep enumerated.

    The ONE exception reads the description (§10.1): a 403 from the poll whose
    description is ``SMITHS_DISABLED`` is ``paused``. The server declares it a
    pause, and stopping on it would leave the bot dead with nothing to restart
    it.
    """
    if isinstance(error, APIError):
        # A 429 is "not yet", from any source: never terminal, never dropped
        # (G11).
        if error.code >= 500 or error.code == 429:
            return "transient"
        if source == "poll" and error.code == 403 and error.description == SMITHS_DISABLED:
            return "paused"
        if source == "poll" and error.code in (401, 403, 409):
            return "terminal"
        if source == "call" and error.code == 401:
            return "terminal"
        return "business"
    if isinstance(error, UsageError):
        return "business"
    return "transient"
