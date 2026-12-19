"""The raw client: a 1:1 wrapper over the four methods, with no loop."""

from __future__ import annotations

import ipaddress
import json
import math
from contextlib import asynccontextmanager
from typing import Any, AsyncIterator, Callable, Mapping, Sequence
from urllib.parse import urlparse

import httpx

from .commands import command_context_body, validate_command_context, validate_commands
from .errors import APIError, DownloadError, TransportError, UsageError
from .files import MAX_AUDIO_BYTES, MAX_DOCUMENT_BYTES, InputFile, mentions_field, multipart_body
from .keyboard import validate_keyboard
from .reactions import reaction_for
from .redact import redact_exception, token_segment
from .types import (
    Attachment,
    Audio,
    AudioList,
    BotCommand,
    BotCommandScope,
    BotIdentity,
    BotMessage,
    Chat,
    ChatAction,
    ChatHistoryPage,
    ChatID,
    InlineKeyboardMarkup,
    MessageID,
    Note,
    Update,
    UserID,
    WebhookInfo,
    chat_from_wire,
    keyboard_to_wire,
    message_from_wire,
    note_from_wire,
    update_from_wire,
    webhook_info_from_wire,
)

#: Server maximums, hardcoded because the server does not publish them yet
#: (request S3 in §13). When it does, these become the fallback.
MAX_LIMIT = 100
MAX_TIMEOUT_SECONDS = 30
#: get_chat_history's page ceiling; the server's default page is 50.
MAX_HISTORY_LIMIT = 100
#: The server's ceiling for answer_callback_query's ``text``, in characters.
MAX_CALLBACK_ANSWER_CHARACTERS = 200

DEFAULT_BASE_URL = "https://apiserver.chasky.io/api/v1"


def _origin_update_id(method: str, value: int | None) -> int | None:
    """origin_update_id is a positive integer, and ``None`` or ``0`` is "not
    set": the field is left out. Anything else is refused here, before any
    request."""
    if value is None or value == 0:
        return None
    if not isinstance(value, int) or isinstance(value, bool) or value < 0:
        raise UsageError(f"{method}: origin_update_id must be a positive integer, got {value!r}")
    return value


class Client:
    """Safe to share; every method is a single request."""

    def __init__(
        self,
        token: str,
        *,
        base_url: str | None = None,
        http: httpx.AsyncClient | None = None,
        on_warning: Callable[[str], None] | None = None,
        allow_insecure_transport: bool = False,
    ) -> None:
        if not token:
            raise UsageError("a bot token is required")
        self._token = token
        self._base_url = (base_url or DEFAULT_BASE_URL).rstrip("/")
        self._warn = on_warning or (lambda _message: None)
        self._owns_http = http is None
        # Room for the longest poll plus latency. Cancellation is the task's
        # job, not this timeout's.
        self._http = http or httpx.AsyncClient(timeout=MAX_TIMEOUT_SECONDS + 15)

        # D8: warn ONCE, at construction. A warning per poll is noise that ends
        # up filtered out of a grep, which is the same as no warning at all.
        if not allow_insecure_transport and _is_insecure(self._base_url):
            self._warn(
                "base_url uses plaintext http:// to a non-loopback host. The bot token "
                "travels in the URL PATH, so every proxy on the way writes it down. Use "
                "https://, or pass allow_insecure_transport=True to accept this."
            )

    async def __aenter__(self) -> "Client":
        return self

    async def __aexit__(self, *_exc: object) -> None:
        await self.aclose()

    async def aclose(self) -> None:
        if self._owns_http:
            await self._http.aclose()

    async def get_me(self) -> BotIdentity:
        raw = await self._call("getMe", {})
        return BotIdentity(
            id=raw.get("id", ""),
            is_bot=True,
            username=raw.get("username", ""),
            # Prefer display_name if the server ever adds it (S2).
            display_name=raw.get("display_name") or raw.get("first_name", ""),
        )

    async def get_updates(
        self,
        *,
        offset: int = 0,
        limit: int | None = None,
        timeout_seconds: int | None = None,
    ) -> list[Update]:
        body = {
            "offset": offset,
            "limit": self._clamp_limit(limit),
            "timeout": self._clamp_timeout(timeout_seconds),
        }
        raw = await self._call("getUpdates", body)
        # A missing or malformed result is an empty batch, never a crash: the
        # poll loop must survive a server that answers something unexpected.
        if not isinstance(raw, list):
            return []
        return [update_from_wire(item) for item in raw]

    async def send_message(
        self,
        *,
        chat_id: ChatID,
        text: str,
        reply_to_message_id: MessageID | None = None,
        idempotency_key: str | None = None,
        mentions: Mapping[str, UserID] | None = None,
        reply_markup: InlineKeyboardMarkup | None = None,
        origin_update_id: int | None = None,
        inbox_id: str | None = None,
        lang: str | None = None,
    ) -> BotMessage:
        """``mentions`` maps a name as it appears in ``text`` to a user id.

        ``origin_update_id`` is the update this message answers. Only an
        organization bot uses it, and only when set: the SDK never fills it in
        from the event. A positive integer; ``0`` leaves it out, anything else
        is refused before any request.

        ``inbox_id`` is the inbox of an ``inbox:conv:`` chat, which the server
        requires there (400 INBOX_ID_REQUIRED) and ignores elsewhere. ``lang``
        is the language of the footer the server appends to a reply an
        organization bot sends to an external customer (inbox or Maildesk):
        ``"es"`` or ``"en"``; anything else, or nothing, is Spanish. Both are
        sent only when set, and ``lang`` is never checked here.

        ``reply_markup`` is the buttons under the message, built with
        ``inline_keyboard``; refused before any request when the server would
        refuse it (G18).
        """
        if not text:
            raise UsageError("send_message requires a non-empty text")
        origin = _origin_update_id("send_message", origin_update_id)
        body: dict[str, Any] = {"chat_id": chat_id, "text": text}
        if reply_to_message_id is not None:
            body["reply_to_message_id"] = reply_to_message_id
        if origin is not None:
            body["origin_update_id"] = origin
        if inbox_id:
            body["inbox_id"] = inbox_id
        if lang:
            body["lang"] = lang
        # Only when there is something to send: the server rejects a null (G12).
        if mentions:
            body["mentions"] = dict(mentions)
        if reply_markup is not None:
            validate_keyboard(reply_markup)
            body["reply_markup"] = keyboard_to_wire(reply_markup)
        headers = {"Idempotency-Key": idempotency_key} if idempotency_key else None
        return message_from_wire(await self._call("sendMessage", body, headers))

    async def send_note(
        self,
        *,
        chat_id: ChatID,
        text: str,
        inbox_id: str | None = None,
        origin_update_id: int | None = None,
        suggested_reply: bool = False,
    ) -> Note:
        """Leave an internal note in an inbox or Maildesk chat.

        Only an organization bot can: a personal token is answered 400
        BAD_REQUEST, and an Atria chat is 400 METHOD_NOT_SUPPORTED_ON_SURFACE.
        ``text`` is up to 4000 characters, checked by the server. ``inbox_id``
        is required by the server on an ``inbox:conv:`` chat and ignored on
        ``inbox:thread:`` and Maildesk. ``suggested_reply`` marks the note as a
        draft reply a member can send to the customer; it needs external bots
        allowed and the ``writeExternal`` capability, and is sent only when true.

        The server has no Idempotency-Key for notes, so a second request is a
        second note. Nothing in this SDK resends one: a transient failure is
        raised as it is, and whether the note arrived is for the author to check
        (``Event.note`` behaves the same).
        """
        if not text:
            raise UsageError("send_note requires a non-empty text")
        origin = _origin_update_id("send_note", origin_update_id)
        body: dict[str, Any] = {"chat_id": chat_id, "text": text}
        if inbox_id:
            body["inbox_id"] = inbox_id
        if origin is not None:
            body["origin_update_id"] = origin
        if suggested_reply:
            body["suggested_reply"] = True
        return note_from_wire(await self._call("sendNote", body))

    async def find_chats(self, *, email: str | None = None, phone: str | None = None) -> list[Chat]:
        """List the chats of the organization that belong to a customer, at
        most 20, as the id, the type and the surface and never a name, an email
        or a phone. Only an organization bot can.

        Exactly one of ``email`` and ``phone``: both or neither is refused
        before any request. The server normalizes the values, so nothing else is
        checked here. It is a read, so ``Bot.find_chats`` retrying it is safe;
        this raw call does not retry.
        """
        if bool(email) == bool(phone):
            raise UsageError("find_chats requires exactly one of email and phone")
        raw = await self._call("findChats", {"email": email} if email else {"phone": phone})
        return [chat_from_wire(chat) for chat in (raw or {}).get("chats") or []]

    async def create_audio_list(self, *, message_id: MessageID, name: str) -> AudioList:
        """Create an audio list for whoever sent ``message_id``: a message a
        person wrote to this bot in the last 24 hours, in the private chat or as
        a mention or a reply to it in a group. A bot cannot name anyone else as
        the owner.

        One message gives one list, so the same call again answers the list
        already made. An older message is 400 MESSAGE_TOO_OLD; one not
        addressed to the bot is 404 MESSAGE_NOT_FOUND. Personal bots only.
        """
        if not message_id:
            raise UsageError("create_audio_list requires a message_id")
        if not name or not name.strip():
            raise UsageError("create_audio_list requires a non-empty name")
        raw = await self._call("createAudioList", {"message_id": message_id, "name": name})
        return AudioList(list_id=raw["list_id"], name=raw["name"], owner_id=raw["owner_id"])

    async def add_audio_to_list(
        self,
        *,
        list_id: str,
        title: str,
        duration: float,
        audio: InputFile,
        idempotency_key: str | None = None,
    ) -> Audio:
        """Upload an audio (m4a, mp3, aac or wav, up to 25 MB) into a list that
        authorizes this bot, streamed like a document. It counts against the
        space of the list's owner. ``duration`` is in seconds, rounded up.

        A shared list takes no audio from a bot: 403 AUDIO_LIST_SHARED. A list
        that does not authorize the bot, or does not exist, is 404
        AUDIO_LIST_NOT_FOUND.
        """
        if not list_id:
            raise UsageError("add_audio_to_list requires a list_id")
        if not title or not title.strip():
            raise UsageError("add_audio_to_list requires a non-empty title")
        if not math.isfinite(duration) or duration <= 0:
            raise UsageError(f"add_audio_to_list requires a positive duration in seconds, got {duration!r}")
        if audio.size > MAX_AUDIO_BYTES:
            raise UsageError(
                f"AUDIO_TOO_LARGE: {audio.file_name} is {audio.size} bytes; "
                f"the limit is {MAX_AUDIO_BYTES} (25 MB)"
            )
        if audio.size <= 0:
            raise UsageError(f"FILE_REQUIRED: {audio.file_name} is empty")
        fields = {"list_id": list_id, "title": title, "duration": str(math.ceil(duration))}
        content_type, length, body = multipart_body(fields, audio, "audio")
        headers = {"Content-Type": content_type, "Content-Length": str(length)}
        if idempotency_key:
            headers["Idempotency-Key"] = idempotency_key
        raw = await self._call("addAudioToList", None, headers, content=body())
        return Audio(
            track_id=raw["track_id"],
            list_id=raw["list_id"],
            title=raw["title"],
            duration=raw["duration"],
            mime_type=raw["mime_type"],
            file_size=raw["file_size"],
        )

    async def send_document(
        self,
        *,
        chat_id: ChatID,
        document: InputFile,
        caption: str | None = None,
        reply_to_message_id: MessageID | None = None,
        idempotency_key: str | None = None,
        mentions: Mapping[str, UserID] | None = None,
        reply_markup: InlineKeyboardMarkup | None = None,
        origin_update_id: int | None = None,
    ) -> BotMessage:
        """Send a file, streamed as multipart with its length (G15).

        A file over 100 MB, or empty, is refused here without a request. The
        server detects the type from the bytes; the name is only what people
        see. Each call reads ``document`` once from its start, so a retry with
        the same ``idempotency_key`` sends the whole file again. ``caption`` is
        up to 1024 characters, and ``mentions`` name people as they appear in it.
        ``reply_markup`` and ``origin_update_id`` are as in ``send_message``; the
        second goes as a text field of the form.
        """
        if document.size > MAX_DOCUMENT_BYTES:
            raise UsageError(
                f"FILE_TOO_LARGE: {document.file_name} is {document.size} bytes; "
                f"the limit is {MAX_DOCUMENT_BYTES} (100 MB)"
            )
        if document.size <= 0:
            raise UsageError(f"FILE_REQUIRED: {document.file_name} is empty")
        if reply_markup is not None:
            validate_keyboard(reply_markup)
        origin = _origin_update_id("send_document", origin_update_id)
        fields = {"chat_id": chat_id}
        if origin is not None:
            fields["origin_update_id"] = str(origin)
        if caption:
            fields["caption"] = caption
        if reply_to_message_id is not None:
            fields["reply_to_message_id"] = reply_to_message_id
        # Only when there is something to send, as in send_message (G12).
        if mentions:
            fields["mentions"] = mentions_field(mentions)
        # A text field holding the JSON object, as with mentions.
        if reply_markup is not None:
            fields["reply_markup"] = json.dumps(
                keyboard_to_wire(reply_markup), ensure_ascii=False, separators=(",", ":")
            )
        content_type, length, body = multipart_body(fields, document)
        headers = {"Content-Type": content_type, "Content-Length": str(length)}
        if idempotency_key:
            headers["Idempotency-Key"] = idempotency_key
        # A Content-Length given with a stream keeps httpx from chunking it.
        # The per-operation timeout still applies to every write, but not to
        # the whole transfer, so a large file is not cut.
        return message_from_wire(await self._call("sendDocument", None, headers, content=body()))

    async def get_chat_history(
        self,
        *,
        chat_id: ChatID,
        before_message_id: MessageID | None = None,
        limit: int | None = None,
    ) -> ChatHistoryPage:
        """One page of a chat's history, newest first.

        Only chats where the bot is an active member; in a group with history
        mode ``since_join``, nothing from before the bot joined.
        ``before_message_id`` is the cursor: the page starts just before that
        message, of the same chat. ``limit`` is 1 to 100, above that it is
        clamped with a warning; unset, the server's default is 50. To walk
        every page, use ``chat_history_pages``.
        """
        body: dict[str, Any] = {"chat_id": chat_id}
        # Only what was given: the server rejects a null (G12).
        if before_message_id is not None:
            body["before_message_id"] = before_message_id
        if limit is not None:
            body["limit"] = self._clamp_history_limit(limit)
        raw = await self._call("getChatHistory", body)
        raw = raw if isinstance(raw, dict) else {}
        messages = raw.get("messages")
        return ChatHistoryPage(
            messages=tuple(
                message_from_wire(item) for item in (messages if isinstance(messages, list) else [])
            ),
            has_more=raw.get("has_more") is True,
        )

    async def chat_history_pages(
        self,
        *,
        chat_id: ChatID,
        before_message_id: MessageID | None = None,
        limit: int | None = None,
    ) -> AsyncIterator[ChatHistoryPage]:
        """Walk a chat's history page by page, newest first (G16)::

            async for page in client.chat_history_pages(chat_id=chat_id, limit=50):
                ...

        The cursor of each request is the ``message_id`` of the last message of
        the page before, exactly as it arrived (G9). A page shorter than
        ``limit`` is not the end: only ``has_more`` false is. Stop early by
        leaving the loop; no request is made for a page that is not asked for.
        """
        before = before_message_id
        while True:
            page = await self.get_chat_history(chat_id=chat_id, before_message_id=before, limit=limit)
            yield page
            if not page.has_more:
                return
            if not page.messages:
                # More remain but there is no message to continue from. Asking
                # again with the same cursor would loop forever on the same answer.
                self._warn(
                    "getChatHistory answered an empty page with has_more; "
                    "the history cannot be read past it"
                )
                return
            before = page.messages[-1].message_id

    async def set_message_reaction(
        self,
        *,
        chat_id: ChatID,
        message_id: MessageID,
        reaction: str,
        origin_update_id: int | None = None,
    ) -> bool:
        """Leave the bot's reaction on a message, replacing the one it had.

        ``""`` removes it. The bot keeps at most one per message, and asking for
        the one it has changes nothing, so a retry is always safe.

        ``reaction`` is an emoji (``"👍"``), a canonical key (``"0x1F44D"``) or
        ``""``. It is converted with ``reaction_key`` here, and refused before
        any request when it cannot be one (G17). ``origin_update_id`` is as in
        ``send_message``. An organization bot (a
        ``bsmt1_`` token) sends the emoji itself instead: its server rejects a
        ``0x`` key, so a canonical key is turned back into the emoji it names.
        """
        key = reaction_for(self._token, reaction)
        body: dict[str, Any] = {"chat_id": chat_id, "message_id": message_id, "reaction": key}
        origin = _origin_update_id("set_message_reaction", origin_update_id)
        if origin is not None:
            body["origin_update_id"] = origin
        await self._call("setMessageReaction", body)
        return True

    async def edit_message_text(
        self,
        *,
        chat_id: ChatID,
        message_id: MessageID,
        text: str,
        reply_markup: InlineKeyboardMarkup | None = None,
    ) -> BotMessage:
        """Change the text of one of the bot's messages, and its keyboard with it (G18).

        Without ``reply_markup`` the keyboard is **removed**, as in Telegram:
        the field is left out, never sent as a null or an empty keyboard, so an
        edit that should keep the buttons has to send them again. The message's
        mentions do not change, and it is marked as edited for every member.

        400 MESSAGE_NOT_CHANGED when the text and the keyboard are the ones it
        already has, and 400 MESSAGE_CANT_BE_EDITED for a message with
        attachments: neither is worth retrying.
        """
        if not text:
            raise UsageError("edit_message_text requires a non-empty text")
        body: dict[str, Any] = {"chat_id": chat_id, "message_id": message_id, "text": text}
        return await self._edit("editMessageText", body, reply_markup)

    async def edit_message_reply_markup(
        self,
        *,
        chat_id: ChatID,
        message_id: MessageID,
        reply_markup: InlineKeyboardMarkup | None = None,
    ) -> BotMessage:
        """Change only the keyboard of one of the bot's messages (G18).

        Works with or without attachments; the text stays and the message is
        not marked as edited. Without ``reply_markup`` the keyboard is removed.

        400 MESSAGE_NOT_CHANGED when the keyboard is the one it already has, or
        there is none to remove: not worth retrying.
        """
        body: dict[str, Any] = {"chat_id": chat_id, "message_id": message_id}
        return await self._edit("editMessageReplyMarkup", body, reply_markup)

    async def _edit(
        self, method: str, body: dict[str, Any], reply_markup: InlineKeyboardMarkup | None
    ) -> BotMessage:
        # The keyboard travels only when there is one: its absence removes it.
        if reply_markup is not None:
            validate_keyboard(reply_markup)
            body["reply_markup"] = keyboard_to_wire(reply_markup)
        return message_from_wire(await self._call(method, body))

    async def answer_callback_query(
        self, *, callback_query_id: str, text: str | None = None, show_alert: bool = False
    ) -> bool:
        """Answer a tap on a callback button (G18).

        The person who tapped sees ``text`` (up to 200 characters), or only the
        end of the loading state without it; ``show_alert`` shows it as a
        dialog instead of a brief notice. A tap is answered once: a second
        answer is 400 CALLBACK_QUERY_ALREADY_ANSWERED, and an unknown or
        expired id (15 minutes) is 400 CALLBACK_QUERY_NOT_FOUND.
        """
        if not callback_query_id:
            raise UsageError("answer_callback_query requires a callback_query_id")
        if text is not None and len(text) > MAX_CALLBACK_ANSWER_CHARACTERS:
            raise UsageError(
                f"TEXT_TOO_LONG: the answer is {len(text)} characters; "
                f"the limit is {MAX_CALLBACK_ANSWER_CHARACTERS}"
            )
        body: dict[str, Any] = {"callback_query_id": callback_query_id}
        if text:
            body["text"] = text
        # Only when true: false is the server's default and a null is refused (M1).
        if show_alert:
            body["show_alert"] = True
        await self._call("answerCallbackQuery", body)
        return True

    async def set_my_commands(
        self,
        commands: Sequence[BotCommand],
        *,
        scope: BotCommandScope | None = None,
        language_code: str | None = None,
    ) -> bool:
        """Replace the bot's command menu (G19).

        The list is checked here first and refused, before any request, when
        the server would refuse it (``validate_commands``). ``[]`` clears the
        menu, like ``delete_my_commands``. Descriptions travel as written.

        Sending the list the server already has changes nothing and spends no
        quota, so a bot can declare its menu on every start. A change has its
        own quota (six in a row, then one every ten seconds); a 429 is raised
        here and retried by ``Bot.set_my_commands``.
        """
        validate_command_context(scope, language_code)
        validate_commands(commands)
        # Always present, also when empty: an absent list is a 400, only [] clears.
        body: dict[str, Any] = {
            "commands": [{"command": c.command, "description": c.description} for c in commands],
            **command_context_body(scope, language_code),
        }
        await self._call("setMyCommands", body)
        return True

    async def get_my_commands(
        self, *, scope: BotCommandScope | None = None, language_code: str | None = None
    ) -> list[BotCommand]:
        """The bot's command menu in its declared order, or ``[]`` when it has none (G19)."""
        validate_command_context(scope, language_code)
        raw = await self._call("getMyCommands", command_context_body(scope, language_code))
        # A missing or malformed result is no menu, never a crash.
        if not isinstance(raw, list):
            return []
        return [
            BotCommand(
                command=item["command"] if isinstance(item, dict) and isinstance(item.get("command"), str) else "",
                description=(
                    item["description"] if isinstance(item, dict) and isinstance(item.get("description"), str) else ""
                ),
            )
            for item in raw
        ]

    async def delete_my_commands(
        self, *, scope: BotCommandScope | None = None, language_code: str | None = None
    ) -> bool:
        """Clear the bot's command menu. Clearing one it does not have changes nothing (G19)."""
        validate_command_context(scope, language_code)
        await self._call("deleteMyCommands", command_context_body(scope, language_code))
        return True

    async def get_webhook_info(self) -> WebhookInfo:
        """Report the bot's webhook state. Empty ``state`` means still polling."""
        raw = await self._call("getWebhookInfo", {})
        return webhook_info_from_wire(raw if isinstance(raw, dict) else {})

    async def send_chat_action(self, *, chat_id: ChatID, action: ChatAction = "typing") -> bool:
        await self._call("sendChatAction", {"chat_id": chat_id, "action": action})
        return True

    @asynccontextmanager
    async def download(self, attachment: Attachment) -> AsyncIterator[AsyncIterator[bytes]]:
        """Stream an attachment's bytes from its ``url`` (G14)::

            async with client.download(attachment) as chunks:
                async for chunk in chunks:
                    out.write(chunk)

        The url is fetched exactly as received: it may carry a signature that
        rebuilding it would break. It points at the media store, not at the Bot
        API, so the request carries no token. Nothing is buffered.
        """
        url = attachment.url
        where = _without_query(url)

        def failure(error: BaseException) -> TransportError:
            # The query may hold a signature that grants access to the file:
            # keep it out of the message, like the token.
            text = redact_exception(error, self._token).replace(url, where)
            return TransportError(f"download of {where} failed: {text}")

        try:
            async with self._http.stream("GET", url, follow_redirects=True) as response:
                if not 200 <= response.status_code < 300:
                    raise DownloadError(response.status_code, where)
                yield _chunks(response, failure)
        except (DownloadError, TransportError):
            raise
        except httpx.HTTPError as error:
            raise failure(error) from error

    def _clamp_limit(self, limit: int | None) -> int:
        if limit is None or limit == 0:
            return MAX_LIMIT
        if limit < 1:
            # The server answers 400 to these. Rejecting locally, with the
            # reason, beats spending a request to be told the same thing less
            # clearly.
            raise UsageError(f"limit must be at least 1, got {limit}")
        if limit > MAX_LIMIT:
            self._warn(f"limit {limit} clamped to the server maximum of {MAX_LIMIT}")
            return MAX_LIMIT
        return limit

    def _clamp_history_limit(self, limit: int) -> int:
        # bool is an int in Python; True is not a limit.
        if not isinstance(limit, int) or isinstance(limit, bool) or limit < 1:
            raise UsageError(f"limit must be an integer of at least 1, got {limit!r}")
        if limit > MAX_HISTORY_LIMIT:
            self._warn(f"history limit {limit} clamped to the server maximum of {MAX_HISTORY_LIMIT}")
            return MAX_HISTORY_LIMIT
        return limit

    def _clamp_timeout(self, seconds: int | None) -> int:
        if seconds is None:
            return 0
        if seconds < 0:
            raise UsageError(f"timeout_seconds must not be negative, got {seconds}")
        if seconds > MAX_TIMEOUT_SECONDS:
            self._warn(
                f"timeout_seconds {seconds} clamped to the server maximum of {MAX_TIMEOUT_SECONDS}"
            )
            return MAX_TIMEOUT_SECONDS
        return seconds

    async def _call(
        self,
        method: str,
        body: Any,
        headers: dict[str, str] | None = None,
        *,
        content: AsyncIterator[bytes] | None = None,
    ) -> Any:
        """POST ``body`` as JSON, or ``content`` as a prepared body."""
        url = f"{self._base_url}/{token_segment(self._token)}/{method}"
        try:
            if content is not None:
                response = await self._http.post(url, content=content, headers=headers)
            else:
                response = await self._http.post(url, json=body, headers=headers)
        except Exception as error:  # noqa: BLE001 - the URL is in here either way
            # Redact before it can reach a log.
            raise TransportError(
                f"{method} could not reach the server: "
                f"{redact_exception(error, self._token)}"
            ) from error

        try:
            envelope = response.json()
        except Exception as error:  # noqa: BLE001
            raise TransportError(
                f"{method} returned a body that is not JSON (HTTP {response.status_code}): "
                f"{redact_exception(error, self._token)}"
            ) from error

        if not isinstance(envelope, dict) or not envelope.get("ok"):
            code = (envelope or {}).get("error_code") or response.status_code
            description = (envelope or {}).get("description") or "UNKNOWN"
            parameters = (envelope or {}).get("parameters")
            retry_after = parameters.get("retry_after") if isinstance(parameters, dict) else None
            if isinstance(retry_after, bool) or not isinstance(retry_after, (int, float)):
                retry_after = None
            raise APIError(code, description, method, retry_after)
        return envelope.get("result")


async def _chunks(
    response: httpx.Response, failure: Callable[[BaseException], TransportError]
) -> AsyncIterator[bytes]:
    try:
        async for chunk in response.aiter_bytes():
            yield chunk
    except httpx.HTTPError as error:
        raise failure(error) from error


def _without_query(url: str) -> str:
    """The url without its query and fragment, which may hold a signature."""
    for mark in "?#":
        url = url.split(mark, 1)[0]
    return url


def _is_insecure(base_url: str) -> bool:
    """Plaintext to a non-loopback host.

    Loopback only, and deliberately not ``*.local``: mDNS can resolve to a real
    machine on the network, and there the token travels in the clear.
    """
    parsed = urlparse(base_url)
    if parsed.scheme != "http":
        return False
    host = (parsed.hostname or "").lower()
    if host == "localhost" or host.endswith(".localhost"):
        return False
    try:
        return not ipaddress.ip_address(host).is_loopback
    except ValueError:
        return True
