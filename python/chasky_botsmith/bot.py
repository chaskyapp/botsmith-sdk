"""The runtime: handlers, dispatch, and a managed Idempotency-Key."""

from __future__ import annotations

import asyncio
import re
import uuid
from dataclasses import dataclass, field
from typing import AsyncIterator, Awaitable, Callable, Mapping, Sequence, TypeVar

import httpx

from .client import Client
from .files import InputFile
from .errors import UsageError, classify, retry_delay
from .polling import Polling, Transport, TransportDeps, _backoff
from .types import (
    BotCommand,
    BotCommandScope,
    Audio,
    AudioList,
    BotMessage,
    CallbackQuery,
    Chat,
    ChatHistoryPage,
    ChatID,
    InlineKeyboardMarkup,
    MessageID,
    Note,
    Update,
    UserID,
)


@dataclass(slots=True)
class Event:
    """One update delivered to a handler, with the shortcuts to answer it."""

    update: Update
    message: BotMessage
    chat_id: ChatID
    client: Client
    _attempts: int = field(repr=False, default=4)
    _on_error: Callable[[BaseException], None] = field(repr=False, default=lambda _e: None)

    async def reply(
        self,
        text: str,
        *,
        reply_to_message_id: MessageID | None = None,
        mentions: Mapping[str, UserID] | None = None,
        reply_markup: InlineKeyboardMarkup | None = None,
        origin_update_id: int | None = None,
        inbox_id: str | None = None,
        lang: str | None = None,
    ) -> BotMessage:
        """Send to this update's chat with a managed Idempotency-Key.

        ``origin_update_id`` is the update this reply answers, for an
        organization bot. It is never filled in from the event: leave it out and
        it is not sent.

        ``inbox_id`` is the inbox of an ``inbox:conv:`` chat; left out, the reply
        uses the incoming message's own (see ``_inbox_for``). ``lang`` is ``"es"``
        or ``"en"``, the language of the footer the server appends to a reply to
        an external customer; it is sent only when set.

        ``reply_markup`` is the buttons under the reply, built with
        ``inline_keyboard`` (G18).
        """
        return await _send_with_retry(
            self.client,
            # G9: the chat id goes back exactly as it arrived. Never parsed,
            # never rebuilt — a real chat id carries "bot:" twice, and anything
            # that takes it apart breaks against a live server.
            chat_id=self.chat_id,
            text=text,
            reply_to_message_id=reply_to_message_id,
            mentions=mentions,
            reply_markup=reply_markup,
            origin_update_id=origin_update_id,
            inbox_id=_inbox_for(self.message, inbox_id),
            lang=lang,
            attempts=self._attempts,
            on_error=self._on_error,
        )

    async def note(
        self,
        text: str,
        *,
        inbox_id: str | None = None,
        suggested_reply: bool = False,
        origin_update_id: int | None = None,
    ) -> Note:
        """Leave an internal note in this update's chat (inbox or Maildesk).

        It is sent once: the server has no Idempotency-Key for notes, so a
        resend after a failure that may have reached it would leave the note
        twice. A transient failure is raised, and the author decides.
        ``suggested_reply`` marks the note as a draft reply a member can send to
        the customer. ``inbox_id`` and ``origin_update_id`` are as in ``reply``.
        """
        return await self.client.send_note(
            chat_id=self.chat_id,
            text=text,
            inbox_id=_inbox_for(self.message, inbox_id),
            suggested_reply=suggested_reply,
            origin_update_id=origin_update_id,
        )

    async def create_audio_list(self, name: str) -> AudioList:
        """``Client.create_audio_list`` for whoever wrote this update's message,
        with this bot authorized to add to it. The same message answers the same
        list, so a transient failure is retried."""

        async def call() -> AudioList:
            return await self.client.create_audio_list(message_id=self.message.message_id, name=name)

        return await _with_retry(call, attempts=self._attempts, on_error=self._on_error)

    async def add_audio_to_list(
        self, *, list_id: str, title: str, duration: float, audio: InputFile
    ) -> Audio:
        """``Bot.add_audio_to_list`` from inside a handler."""
        return await _add_audio_with_retry(
            self.client,
            list_id=list_id,
            title=title,
            duration=duration,
            audio=audio,
            attempts=self._attempts,
            on_error=self._on_error,
        )

    async def reply_document(
        self,
        document: InputFile,
        *,
        caption: str | None = None,
        reply_to_message_id: MessageID | None = None,
        mentions: Mapping[str, UserID] | None = None,
        reply_markup: InlineKeyboardMarkup | None = None,
        origin_update_id: int | None = None,
    ) -> BotMessage:
        """Send a file to this update's chat with a managed Idempotency-Key.

        ``origin_update_id`` is as in ``reply``.

        A transient failure resends the whole file, read again from its start,
        under the same key; a 413 is not resent (G15).
        """

        async def send(key: str) -> BotMessage:
            return await self.client.send_document(
                chat_id=self.chat_id,
                document=document,
                caption=caption,
                reply_to_message_id=reply_to_message_id,
                mentions=mentions,
                reply_markup=reply_markup,
                origin_update_id=origin_update_id,
                idempotency_key=key,
            )

        return await _with_key_retry(send, attempts=self._attempts, on_error=self._on_error)

    async def react(self, reaction: str) -> None:
        """Set the bot's reaction on this update's message: an emoji, a
        canonical key, or ``""`` to remove it.

        A transient failure is retried; no Idempotency-Key is needed because
        asking for the reaction the bot already has changes nothing (G17).
        """

        async def call() -> bool:
            return await self.client.set_message_reaction(
                chat_id=self.chat_id, message_id=self.message.message_id, reaction=reaction
            )

        await _with_retry(call, attempts=self._attempts, on_error=self._on_error)

    def history(self, *, limit: int | None = None) -> AsyncIterator[ChatHistoryPage]:
        """This chat's history, page by page, newest first (G16)::

            async for page in event.history(limit=50):
                ...
        """
        return self.client.chat_history_pages(chat_id=self.chat_id, limit=limit)

    async def typing(self) -> None:
        """Explicit on purpose: the runtime never sends a chat action itself.

        Whether the indicator helps depends on how long the bot takes to
        answer, which is the author's call and not the SDK's.
        """
        await self.client.send_chat_action(chat_id=self.chat_id)


Handler = Callable[[Event], Awaitable[None]]


@dataclass(slots=True)
class CallbackEvent:
    """A tap on one of the bot's callback buttons (G18)."""

    update: Update
    callback_query: CallbackQuery
    client: Client
    _attempts: int = field(repr=False, default=4)
    _on_error: Callable[[BaseException], None] = field(repr=False, default=lambda _e: None)

    async def answer(self, text: str | None = None, *, show_alert: bool = False) -> None:
        """``answer_callback_query`` for this tap.

        Call it once: a second answer is 400 CALLBACK_QUERY_ALREADY_ANSWERED,
        raised and never retried. A transient failure (a 429, a 5xx, the
        network) is retried. The runtime never answers on its own: a tap left
        unanswered ends its loading state after 15 seconds.
        """

        async def call() -> bool:
            return await self.client.answer_callback_query(
                callback_query_id=self.callback_query.id, text=text, show_alert=show_alert
            )

        await _with_retry(call, attempts=self._attempts, on_error=self._on_error)

    async def edit_text(self, text: str, *, reply_markup: InlineKeyboardMarkup | None = None) -> BotMessage:
        """``edit_message_text`` on the tapped message.

        Without ``reply_markup`` the keyboard is removed, as in Telegram. A
        transient failure is retried; 400 MESSAGE_NOT_CHANGED is raised and
        never retried. Raises ``UsageError`` when the tap carried no message.
        """
        message = self._tapped_message("edit_text")

        async def call() -> BotMessage:
            return await self.client.edit_message_text(
                chat_id=message.chat.id, message_id=message.message_id, text=text, reply_markup=reply_markup
            )

        return await _with_retry(call, attempts=self._attempts, on_error=self._on_error)

    async def edit_reply_markup(self, reply_markup: InlineKeyboardMarkup | None = None) -> BotMessage:
        """``edit_message_reply_markup`` on the tapped message: only the buttons change.

        Without a keyboard, it removes the one the message has. Retried and
        raised like ``edit_text``.
        """
        message = self._tapped_message("edit_reply_markup")

        async def call() -> BotMessage:
            return await self.client.edit_message_reply_markup(
                chat_id=message.chat.id, message_id=message.message_id, reply_markup=reply_markup
            )

        return await _with_retry(call, attempts=self._attempts, on_error=self._on_error)

    def _tapped_message(self, shortcut: str) -> BotMessage:
        if self.callback_query.message is None:
            raise UsageError(
                f"{shortcut}: the tap carried no message to edit; use the client with its chat and message ids"
            )
        return self.callback_query.message


CallbackHandler = Callable[[CallbackEvent], Awaitable[None]]

#: Sees every update, including ones with no message (G10).
UpdateHandler = Callable[[Update], Awaitable[None]]


class Bot:
    def __init__(
        self,
        token: str,
        *,
        base_url: str | None = None,
        transport: Transport | None = None,
        send_attempts: int = 4,
        http: httpx.AsyncClient | None = None,
        on_warning: Callable[[str], None] | None = None,
        allow_insecure_transport: bool = False,
    ) -> None:
        self.client = Client(
            token,
            base_url=base_url,
            http=http,
            on_warning=on_warning,
            allow_insecure_transport=allow_insecure_transport,
        )
        self._transport = transport or Polling()
        self._attempts = send_attempts
        self._commands: dict[str, Handler] = {}
        self._handlers: list[Handler] = []
        self._attachment_handlers: list[Handler] = []
        self._callback_handlers: list[CallbackHandler] = []
        self._update_handlers: list[UpdateHandler] = []
        self._error_listeners: list[Callable[[BaseException], None]] = []
        self._running = False
        #: Learned from getMe the first time a suffixed command needs it (G13).
        self._username: str | None = None

    def command(self, name: str) -> Callable[[Handler], Handler]:
        """Register a handler for ``/name``, as a decorator."""

        def decorate(handler: Handler) -> Handler:
            self._commands[name.lstrip("/")] = handler
            return handler

        return decorate

    def on_text(self, handler: Handler) -> Handler:
        """Register a handler for any text that matched no command."""
        self._handlers.append(handler)
        return handler

    def on_attachment(self, handler: Handler) -> Handler:
        """Register a handler for a message that carries attachments (G14).

        It runs instead of the command and text handlers: such a message has an
        empty ``text``, and what was written is ``caption``.
        """
        self._attachment_handlers.append(handler)
        return handler

    def on_callback_query(self, handler: CallbackHandler) -> CallbackHandler:
        """Register a handler for a tap on a callback button (G18).

        The update carries no message, so the command and text handlers never
        see it.
        """
        self._callback_handlers.append(handler)
        return handler

    def on_update(self, handler: UpdateHandler) -> UpdateHandler:
        """Run for EVERY update, before command and text dispatch (G10).

        That includes updates with no message and kinds this version has no
        field for; ``update.raw`` still carries them.
        """
        self._update_handlers.append(handler)
        return handler

    def on_error(self, listener: Callable[[BaseException], None]) -> Callable[[BaseException], None]:
        self._error_listeners.append(listener)
        return listener

    async def set_my_commands(
        self,
        commands: Sequence[BotCommand],
        *,
        scope: BotCommandScope | None = None,
        language_code: str | None = None,
    ) -> None:
        """``Client.set_my_commands``, retried when the failure is transient (G19).

        A 429 waits ``retry_after``; a 5xx and the network are retried. A
        refused list (a usage error, or a 400 such as COMMANDS_INVALID) is
        raised at once.
        """

        async def call() -> bool:
            return await self.client.set_my_commands(commands, scope=scope, language_code=language_code)

        await _with_retry(call, attempts=self._attempts, on_error=self._emit_error)

    async def get_my_commands(
        self, *, scope: BotCommandScope | None = None, language_code: str | None = None
    ) -> list[BotCommand]:
        """The menu as the server has it, in order. Retried like ``set_my_commands`` (G19)."""

        async def call() -> list[BotCommand]:
            return await self.client.get_my_commands(scope=scope, language_code=language_code)

        return await _with_retry(call, attempts=self._attempts, on_error=self._emit_error)

    async def delete_my_commands(
        self, *, scope: BotCommandScope | None = None, language_code: str | None = None
    ) -> None:
        """Clear the menu. Retried like ``set_my_commands`` (G19)."""

        async def call() -> bool:
            return await self.client.delete_my_commands(scope=scope, language_code=language_code)

        await _with_retry(call, attempts=self._attempts, on_error=self._emit_error)

    async def find_chats(self, *, email: str | None = None, phone: str | None = None) -> list[Chat]:
        """``Client.find_chats``, retried when the failure is transient.

        It only reads, so a resend is safe; a 429 SMITH_FIND_CHATS_RATE_LIMITED
        waits its ``retry_after``.
        """

        async def call() -> list[Chat]:
            return await self.client.find_chats(email=email, phone=phone)

        return await _with_retry(call, attempts=self._attempts, on_error=self._emit_error)

    async def add_audio_to_list(
        self, *, list_id: str, title: str, duration: float, audio: InputFile
    ) -> Audio:
        """``Client.add_audio_to_list`` with a managed Idempotency-Key: a
        transient failure resends the whole file under the same key."""
        return await _add_audio_with_retry(
            self.client,
            list_id=list_id,
            title=title,
            duration=duration,
            audio=audio,
            attempts=self._attempts,
            on_error=self._emit_error,
        )

    async def run(self) -> None:
        """Poll until cancelled, or until a terminal failure, which is raised.

        There is no ``on_fatal``: in Python an error that ends the loop is an
        exception, and callers already know how to handle one.
        """
        # G1: one in-flight poll per instance. Two overlapping polls on one bot
        # used to split the updates silently; the server now answers 409, but
        # the SDK should never be the one causing it.
        if self._running:
            raise UsageError("this bot is already running")
        self._running = True
        try:
            await self._transport.run(
                TransportDeps(
                    client=self.client,
                    on_update=self._dispatch,
                    on_error=self._emit_error,
                )
            )
        finally:
            self._running = False

    async def aclose(self) -> None:
        await self.client.aclose()

    async def __aenter__(self) -> "Bot":
        return self

    async def __aexit__(self, *_exc: object) -> None:
        await self.aclose()

    def _emit_error(self, error: BaseException) -> None:
        for listener in self._error_listeners:
            listener(error)

    async def _dispatch(self, update: Update) -> None:
        for update_handler in self._update_handlers:
            await update_handler(update)
        if update.callback_query is not None:
            callback_event = CallbackEvent(
                update=update,
                callback_query=update.callback_query,
                client=self.client,
                _attempts=self._attempts,
                _on_error=self._emit_error,
            )
            for callback_handler in self._callback_handlers:
                await callback_handler(callback_event)
            return
        if update.message is None:
            return
        event = Event(
            update=update,
            message=update.message,
            chat_id=update.message.chat.id,
            client=self.client,
            _attempts=self._attempts,
            _on_error=self._emit_error,
        )
        if update.message.attachments:
            # Never the text handler: it would see "" and answer a file as if
            # it were an empty message (G14).
            for attachment_handler in self._attachment_handlers:
                await attachment_handler(event)
            return
        handler = await self._command_handler(update.message.text)
        if handler is not None:
            await handler(event)
            return
        for fallback in self._handlers:
            await fallback(event)

    async def _command_handler(self, text: str) -> Handler | None:
        """The handler for a command addressed to this bot, if any (G13)."""
        name, target = _parse_command(text)
        handler = self._commands.get(name) if name else None
        if handler is None or target is None:
            return handler
        if self._username is None:
            # Asked once, and only when a suffix makes it matter. A failure is
            # not cached: it surfaces like any handler failure and the next
            # suffixed command asks again.
            self._username = (await self.client.get_me()).username
        return handler if _same_username(target, self._username) else None


def _inbox_for(message: BotMessage, explicit: str | None) -> str | None:
    """The inbox id a shortcut sends: the caller's, else, in an ``inbox:conv:``
    chat, the one of the message being answered, which is the inbox the server
    requires there. It is read from the message's own fields (surface, type and
    inbox id) and never from the chat id, which stays opaque (G9). Anywhere else
    nothing is added: the server ignores it."""
    if explicit:
        return explicit
    if message.chat.surface == "inbox" and message.chat.type == "conversation":
        return message.inbox_id
    return None


async def _send_with_retry(
    client: Client,
    *,
    chat_id: ChatID,
    text: str,
    reply_to_message_id: MessageID | None,
    mentions: Mapping[str, UserID] | None,
    reply_markup: InlineKeyboardMarkup | None,
    origin_update_id: int | None,
    inbox_id: str | None,
    lang: str | None,
    attempts: int,
    on_error: Callable[[BaseException], None],
) -> BotMessage:
    """G4: one key per logical message, the SAME key on every retry of THAT one.

    The key is generated once, outside the loop. A fresh key per attempt turns
    a retry into a second message — the user sees the bot answer twice — and
    reusing one key across different messages makes the server discard the
    second SILENTLY, which is worse because it looks like it worked.
    """

    async def send(key: str) -> BotMessage:
        return await client.send_message(
            chat_id=chat_id,
            text=text,
            reply_to_message_id=reply_to_message_id,
            mentions=mentions,
            reply_markup=reply_markup,
            origin_update_id=origin_update_id,
            inbox_id=inbox_id,
            lang=lang,
            idempotency_key=key,
        )

    return await _with_key_retry(send, attempts=attempts, on_error=on_error)


_T = TypeVar("_T")


async def _add_audio_with_retry(
    client: Client,
    *,
    list_id: str,
    title: str,
    duration: float,
    audio: InputFile,
    attempts: int,
    on_error: Callable[[BaseException], None],
) -> Audio:
    async def send(key: str) -> Audio:
        return await client.add_audio_to_list(
            list_id=list_id, title=title, duration=duration, audio=audio, idempotency_key=key
        )

    return await _with_key_retry(send, attempts=attempts, on_error=on_error)


async def _with_key_retry(
    send: Callable[[str], Awaitable[_T]],
    *,
    attempts: int,
    on_error: Callable[[BaseException], None],
) -> _T:
    """One logical send: one key, generated once, the same on every attempt."""
    key = str(uuid.uuid4())

    async def call() -> BotMessage:
        return await send(key)

    return await _with_retry(call, attempts=attempts, on_error=on_error)


async def _with_retry(
    call: Callable[[], Awaitable[_T]],
    *,
    attempts: int,
    on_error: Callable[[BaseException], None],
) -> _T:
    """Retry the transient (G7, G11); anything else is raised at once."""
    last_error: BaseException | None = None
    for attempt in range(1, attempts + 1):
        try:
            return await call()
        except asyncio.CancelledError:
            raise
        except Exception as error:  # noqa: BLE001 - classify decides
            last_error = error
            if classify(error, "call") != "transient":
                raise
            if attempt == attempts:
                break
            on_error(error)
            # A 429 says how long to wait (G11).
            await asyncio.sleep(retry_delay(error, _backoff(attempt, 0.25, 4.0)))
    assert last_error is not None
    raise last_error


#: The server's rule (isCommandFor): the command word runs from the slash to
#: the first whitespace, with no trimming before the slash.
_COMMAND_WORD = re.compile(r"/([^ \t\r\n]*)")


def _parse_command(text: str) -> tuple[str, str | None]:
    """Split ``/name@target args`` into ``(name, target)``.

    ``target`` is None when there is no ``@``, and ``""`` for a bare ``/name@``,
    which addresses no bot and so is never this one. A name of ``""`` means the
    text is not a command at all.
    """
    match = _COMMAND_WORD.match(text)
    if match is None:
        return "", None
    name, at, target = match.group(1).partition("@")
    return name, (target if at else None)


def _same_username(target: str, username: str) -> bool:
    """Case-insensitive, with a leading ``@`` ignored on the bot's side."""
    return target != "" and target.lower() == username.removeprefix("@").lower()
