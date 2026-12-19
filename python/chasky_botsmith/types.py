"""Domain types. See §7.1 of ../../docs/00-spec.md."""

from __future__ import annotations

from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Literal

# Identifiers are strings and this package never converts one. See §9 of the
# contract: a real chat id carries the "bot:" prefix twice, so anything that
# "understands" the format well enough to take it apart breaks on a live
# server. An id is an opaque label.
ChatID = str
UserID = str
MessageID = str

# The one numeric identifier: an int counter, one per bot. Python ints are
# arbitrary precision, so the 2^53 caveat the JavaScript SDK carries does not
# apply here. Gaps in the sequence are valid and are not loss.
UpdateID = int

ChatAction = Literal["typing"]


@dataclass(frozen=True, slots=True)
class WebhookInfo:
    """What ``get_webhook_info`` reports.

    An empty ``state`` means the bot has no destination registered and is still
    polling; ``active`` and ``suspended`` are the webhook states.
    ``has_secret_token`` answers "is one configured", never "which one" — the
    server does not reveal it and neither does this.
    """

    url: str
    has_secret_token: bool
    pending_update_count: int
    #: The LAST RUN of failures, not all time: a successful delivery clears
    #: them. An error from three days ago beside a working webhook explains
    #: nothing.
    last_error_at: datetime | None = None
    last_error_message: str | None = None
    #: Empty while polling.
    state: str | None = None
    #: The preview (``sk_`` and six hex) of the developer key the webhook was
    #: registered with: which key a rotation has to move it off. Never the key
    #: and never its hash. Revoking that key suspends the webhook with
    #: ``WEBHOOK_KEY_REVOKED``.
    developer_key_preview: str | None = None


def webhook_info_from_wire(raw: dict[str, Any]) -> WebhookInfo:
    last_error = raw.get("last_error_date")
    return WebhookInfo(
        url=raw.get("url", ""),
        has_secret_token=raw.get("has_secret_token", False),
        pending_update_count=raw.get("pending_update_count", 0),
        last_error_at=datetime.fromtimestamp(last_error, tz=timezone.utc) if last_error else None,
        last_error_message=raw.get("last_error_message") or None,
        state=raw.get("state") or None,
        developer_key_preview=raw.get("developer_key_preview") or None,
    )


@dataclass(frozen=True, slots=True)
class User:
    id: UserID
    name: str
    #: Sent in groups. None in a 1:1, where the sender is always a person.
    is_bot: bool | None = None
    #: The person's handle inside the organization, sent only to an
    #: organization bot and only when the person has one. None means "has
    #: none", which is not the same as "": both arrive exactly as sent.
    username: str | None = None
    #: The sender's address, sent only to an organization bot and only for a
    #: Maildesk ticket. None when not said.
    email: str | None = None


@dataclass(frozen=True, slots=True)
class Chat:
    id: ChatID
    #: "private" or "group" for a personal bot; an organization bot also sees
    #: "thread", "conversation" and "ticket". A plain str on purpose: a value
    #: this version does not know must still decode (G10).
    type: str
    #: Groups only.
    title: str | None = None
    #: Where the chat lives ("atria", "inbox" or "maildesk"), sent only to an
    #: organization bot. A plain str on purpose, like ``type`` (G10). None when
    #: not said.
    surface: str | None = None


@dataclass(frozen=True, slots=True)
class Mention:
    """A person the message mentions. Bots are never listed."""

    #: As received; an id is an opaque label.
    user_id: UserID
    name: str


@dataclass(frozen=True, slots=True)
class ReplyTo:
    """The message a reply answers: just what the server embeds."""

    message_id: MessageID
    from_user: User
    text: str


@dataclass(frozen=True, slots=True)
class Attachment:
    """A file attached to a message (G14).

    ``url`` is the only way to the file: there is no getFile. It may expire
    within hours, so download it when the update arrives
    (``Client.download``) and do not store it.
    """

    #: Opaque, like every identifier (G9).
    file_id: str
    #: "image", "video", "audio", "voice" or "document" today. A plain str on
    #: purpose: a kind this version does not know still arrives (G10).
    kind: str
    file_name: str
    mime_type: str
    #: Bytes.
    file_size: int
    url: str
    #: Images and videos, when the server knows them.
    width: int | None = None
    height: int | None = None
    #: Seconds, for audio, voice and video, when the server knows it.
    duration: int | None = None


@dataclass(frozen=True, slots=True)
class InlineKeyboardButton:
    """One button of an inline keyboard (G18).

    It carries exactly one of ``callback_data`` (a tap reaches the bot as a
    ``CallbackQuery``) or ``url`` (an https link the client opens; the bot is
    not told). Build it with ``callback_button`` or ``url_button``.
    """

    #: 1 to 64 characters after trimming spaces.
    text: str
    #: 1 to 64 BYTES, not characters. Empty means the button has none.
    callback_data: str = ""
    #: Absolute https, with a host and no user or password, up to 2048 bytes.
    url: str = ""


@dataclass(frozen=True, slots=True)
class InlineKeyboardMarkup:
    """Rows of buttons, top to bottom: 1 to 10 rows, 1 to 8 a row, 50 in all."""

    inline_keyboard: tuple[tuple[InlineKeyboardButton, ...], ...]


@dataclass(frozen=True, slots=True)
class BotCommand:
    """A command the app offers in the bot's menu, when someone types ``/`` (G19).

    It only helps people write it: the bot still receives a plain text message,
    ``/command`` and whatever follows, and has to handle any other text too.
    """

    #: 1 to 32 of ``a-z``, ``0-9`` and ``_``, without the slash.
    command: str
    #: 1 to 256 characters on one line, counted after trimming spaces.
    description: str


@dataclass(frozen=True, slots=True)
class BotCommandScope:
    """Which chats a list applies to. Reserved: only ``"default"`` today."""

    type: str = "default"


@dataclass(frozen=True, slots=True)
class Note:
    """What ``send_note`` returns: the id of the note and the chat it is in."""

    note_id: str
    chat: Chat


@dataclass(frozen=True, slots=True)
class BotMessage:
    message_id: MessageID
    from_user: User
    chat: Chat
    #: The wire carries seconds since the epoch; this is timezone-aware UTC.
    date: datetime
    #: Empty when the message carries attachments: their text is ``caption``.
    text: str
    reply_to_message: ReplyTo | None = None
    #: The people mentioned (G12). Empty when none.
    mentions: tuple[Mention, ...] = ()
    #: True only when the message mentions THIS bot.
    mentioned: bool = False
    #: What was written with the attachments. Empty when nothing was.
    caption: str = ""
    #: At most 10 (G14). Empty when none.
    attachments: tuple[Attachment, ...] = ()
    #: True when the message had more than the 10 attachments delivered.
    attachments_truncated: bool = False
    #: The keyboard the message carries. Only on the bot's own messages: a sent
    #: message, its history, and the message of a callback query (G18).
    reply_markup: InlineKeyboardMarkup | None = None
    #: The inbox the message belongs to, sent only to an organization bot.
    #: Opaque (G9). None when absent.
    inbox_id: str | None = None
    #: True for an internal note of an organization's inbox or ticket.
    is_note: bool = False
    #: True when a Maildesk message has attachments the server does not list.
    #: Such a message can arrive with an empty ``text`` and no ``attachments``:
    #: it reaches the text handler, not the attachment handler, because there
    #: is no file to give that one.
    has_attachments: bool = False


@dataclass(frozen=True, slots=True)
class CallbackQuery:
    """A person tapped a callback button of one of the bot's messages (G18)."""

    #: Answer it with ``answer_callback_query``, once, within 15 minutes.
    id: str
    #: Who tapped.
    from_user: User
    #: The tapped button's ``callback_data``, exactly as the bot set it.
    data: str
    #: The message tapped, with the keyboard it had when tapped.
    message: BotMessage | None = None


@dataclass(frozen=True, slots=True)
class ChatHistoryPage:
    """One page of ``get_chat_history``, newest message first (G16).

    A page can hold fewer messages than the limit while ``has_more`` is true:
    the server drops what a bot cannot read after counting the page. Only
    ``has_more`` says whether older messages remain.
    """

    messages: tuple[BotMessage, ...]
    has_more: bool


@dataclass(frozen=True, slots=True)
class ChatMemberState:
    """The bot's standing in a chat. ``status`` is free text, like Chat.type."""

    status: str
    read_mode: str | None = None
    history_mode: str | None = None


@dataclass(frozen=True, slots=True)
class ChatMemberUpdated:
    """The bot was added to a chat, had its modes changed, or left (G10)."""

    chat: Chat
    from_user: User
    date: datetime
    old_state: ChatMemberState
    new_state: ChatMemberState


@dataclass(frozen=True, slots=True)
class Update:
    update_id: UpdateID
    message: BotMessage | None = None
    my_chat_member: ChatMemberUpdated | None = None
    callback_query: CallbackQuery | None = None
    #: The update exactly as received, so a kind this version has no field for
    #: is still readable (G10).
    raw: dict[str, Any] = field(default_factory=dict, repr=False, compare=False)


@dataclass(frozen=True, slots=True)
class BotIdentity:
    id: UserID
    is_bot: bool
    username: str
    #: Mapped from the server's ``first_name``, which is Telegram-shaped while
    #: the rest of the contract is Chasky-shaped. Server request S2 in §13.
    display_name: str


def _user(raw: dict[str, Any] | None) -> User:
    raw = raw or {}
    is_bot = raw.get("is_bot")
    username = raw.get("username")
    email = raw.get("email")
    return User(
        id=raw.get("id", ""),
        name=raw.get("name", ""),
        is_bot=is_bot if isinstance(is_bot, bool) else None,
        username=username if isinstance(username, str) else None,
        email=email if isinstance(email, str) else None,
    )


def _chat(raw: dict[str, Any]) -> Chat:
    surface = raw.get("surface")
    return Chat(
        id=raw["id"],
        type=raw.get("type", ""),
        title=raw.get("title"),
        surface=surface if isinstance(surface, str) else None,
    )


def chat_from_wire(raw: dict[str, Any]) -> Chat:
    return _chat(raw)


def note_from_wire(raw: dict[str, Any]) -> Note:
    return Note(note_id=raw["note_id"], chat=_chat(raw["chat"]))


def _state(raw: dict[str, Any] | None) -> ChatMemberState:
    raw = raw or {}
    return ChatMemberState(
        status=raw.get("status", ""),
        read_mode=raw.get("read_mode") or None,
        history_mode=raw.get("history_mode") or None,
    )


def _date(raw: dict[str, Any]) -> datetime:
    return datetime.fromtimestamp(raw.get("date", 0), tz=timezone.utc)


def _positive(value: Any) -> int | None:
    # bool is an int in Python; a true "width" is not a width.
    return value if isinstance(value, int) and not isinstance(value, bool) and value > 0 else None


def _attachment(raw: dict[str, Any]) -> Attachment:
    return Attachment(
        file_id=raw.get("file_id", ""),
        kind=raw.get("kind", ""),
        file_name=raw.get("file_name", ""),
        mime_type=raw.get("mime_type", ""),
        file_size=raw.get("file_size", 0),
        url=raw.get("url", ""),
        width=_positive(raw.get("width")),
        height=_positive(raw.get("height")),
        duration=_positive(raw.get("duration")),
    )


def keyboard_to_wire(markup: InlineKeyboardMarkup) -> dict[str, Any]:
    """Telegram's names, and only the field each button uses (G18, M1)."""
    rows = []
    for row in markup.inline_keyboard:
        buttons = []
        for button in row:
            wire: dict[str, Any] = {"text": button.text}
            if button.callback_data:
                wire["callback_data"] = button.callback_data
            if button.url:
                wire["url"] = button.url
            buttons.append(wire)
        rows.append(buttons)
    return {"inline_keyboard": rows}


def keyboard_from_wire(raw: Any) -> InlineKeyboardMarkup | None:
    """A missing or empty keyboard is no keyboard."""
    rows = raw.get("inline_keyboard") if isinstance(raw, dict) else None
    if not isinstance(rows, list) or not rows:
        return None
    return InlineKeyboardMarkup(
        inline_keyboard=tuple(
            tuple(
                InlineKeyboardButton(
                    text=b.get("text") or "",
                    callback_data=b.get("callback_data") or "",
                    url=b.get("url") or "",
                )
                for b in (row if isinstance(row, list) else [])
                if isinstance(b, dict)
            )
            for row in rows
        )
    )


def message_from_wire(raw: dict[str, Any]) -> BotMessage:
    reply = raw.get("reply_to_message")
    return BotMessage(
        message_id=raw.get("message_id", ""),
        from_user=_user(raw.get("from")),
        chat=_chat(raw["chat"]),
        date=_date(raw),
        text=raw.get("text", ""),
        mentions=tuple(
            Mention(user_id=m.get("user_id", ""), name=m.get("name") or "")
            for m in raw.get("mentions") or []
        ),
        mentioned=raw.get("mentioned") is True,
        caption=raw.get("caption") or "",
        attachments=tuple(_attachment(a) for a in raw.get("attachments") or [] if isinstance(a, dict)),
        attachments_truncated=raw.get("attachments_truncated") is True,
        reply_to_message=(
            ReplyTo(
                message_id=reply.get("message_id", ""),
                from_user=_user(reply.get("from")),
                text=reply.get("text", ""),
            )
            if reply
            else None
        ),
        reply_markup=keyboard_from_wire(raw.get("reply_markup")),
        inbox_id=raw["inbox_id"] if isinstance(raw.get("inbox_id"), str) else None,
        is_note=raw.get("is_note") is True,
        has_attachments=raw.get("has_attachments") is True,
    )


def update_from_wire(raw: dict[str, Any]) -> Update:
    message = raw.get("message")
    member = raw.get("my_chat_member")
    callback = raw.get("callback_query")
    return Update(
        update_id=raw["update_id"],
        message=message_from_wire(message) if message else None,
        my_chat_member=(
            ChatMemberUpdated(
                chat=_chat(member["chat"]),
                from_user=_user(member.get("from")),
                date=_date(member),
                old_state=_state(member.get("old_state")),
                new_state=_state(member.get("new_state")),
            )
            if member
            else None
        ),
        callback_query=(
            CallbackQuery(
                id=callback.get("id", ""),
                from_user=_user(callback.get("from")),
                data=callback.get("data") or "",
                message=message_from_wire(callback["message"]) if callback.get("message") else None,
            )
            if callback
            else None
        ),
        raw=raw,
    )


@dataclass(frozen=True, slots=True)
class AudioList:
    """A list in Chasky's audio library. It belongs to the person who asked the
    bot for it, is born private and counts against their space."""

    list_id: str
    name: str
    owner_id: UserID


@dataclass(frozen=True, slots=True)
class Audio:
    """One audio of a list; ``duration`` is in seconds, ``file_size`` in bytes."""

    track_id: str
    list_id: str
    title: str
    duration: float
    mime_type: str
    file_size: int
