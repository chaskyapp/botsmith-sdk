"""Binds chasky_botsmith to the conformance runner."""

from __future__ import annotations

import asyncio
import os
import shutil
import tempfile

from typing import Any

from chasky_botsmith import (
    APIError,
    Attachment,
    Bot,
    BotCommand,
    BotCommandScope,
    BotMessage,
    CallbackEvent,
    Chat,
    Event,
    InlineKeyboardMarkup,
    InputFile,
    Polling,
    Update,
    callback_button,
    inline_keyboard,
    url_button,
)

from .runner import BotOptions, BotUnderTest, ReportedError


class SDKBot:
    def __init__(self, options: BotOptions) -> None:
        self.stopped_itself = False
        self.handler_runs: dict[int, int] = {}
        self.errors: list[ReportedError] = []
        self.warnings: list[str] = []
        self.attachments_seen: list[dict[str, Any]] = []
        self.history_seen: list[dict[str, Any]] = []
        self.messages_seen: list[dict[str, Any]] = []
        self.callbacks_seen: list[dict[str, Any]] = []
        self.commands_seen: list[list[dict[str, str]]] = []
        self.calls_seen: list[dict[str, Any]] = []
        self._task: asyncio.Task[None] | None = None

        spec = options.handler
        self._scratch: str | None = None
        document: InputFile | None = None
        audio: InputFile | None = None
        if spec.get("replyDocument") or spec.get("audioList"):
            scratch = self._scratch = tempfile.mkdtemp(prefix="botsmith-conformance-")

            def sparse(file: dict[str, Any]) -> InputFile:
                # Sparse: the size is what the case is about, and a 100 MB file
                # of holes costs no disk and no time to create.
                path = os.path.join(scratch, file["fileName"])
                with open(path, "wb") as handle:
                    handle.truncate(file["bytes"])
                return InputFile.from_path(path)

            if spec.get("replyDocument"):
                document = sparse(spec["replyDocument"])
            if spec.get("audioList"):
                audio = sparse(spec["audioList"])
        self._bot = Bot(
            options.token,
            base_url=options.base_url,
            transport=Polling(
                limit=options.limit,
                timeout_seconds=options.timeout_seconds,
                # Short so a case exercising a retry finishes inside its timeout.
                retry_base=0.02,
                retry_max=0.2,
                paused_retry=0.02,
            ),
            on_warning=self.warnings.append,
        )

        # Counted in the catch-all hook, so an update kind the SDK has no type
        # for is counted too (G10).
        @self._bot.on_update
        async def count(update: Update) -> None:
            self.handler_runs[update.update_id] = self.handler_runs.get(update.update_id, 0) + 1

        @self._bot.on_text
        async def handle(event: Event) -> None:
            update_id = event.update.update_id
            if update_id in (spec.get("throwOnUpdateIds") or []):
                raise RuntimeError(f"handler failed on update {update_id}")
            if spec.get("recordMessages"):
                self.messages_seen.append(_record_message(update_id, event.message))
            if spec.get("readHistory"):
                message_ids: list[str] = []
                async for page in event.history(limit=spec["readHistory"]["limit"]):
                    message_ids.extend(m.message_id for m in page.messages)
                self.history_seen.append({"updateId": update_id, "messageIds": message_ids})
            if spec.get("react") is not None:
                await event.react(spec["react"])
            for call in spec.get("myCommands") or []:
                # Each call on its own: a refused one is reported and the next still runs.
                try:
                    await self._call_my_commands(call)
                except Exception as error:  # noqa: BLE001 - reported, by contract
                    self._record(error)
            for bot_call in spec.get("calls") or []:
                # As with myCommands: a refused call is reported and the next runs.
                try:
                    await self._call_bot(event, bot_call)
                except Exception as error:  # noqa: BLE001 - reported, by contract
                    self._record(error)
            if audio is not None:
                wanted = spec["audioList"]
                created = await event.create_audio_list(wanted["name"])
                await event.add_audio_to_list(
                    list_id=created.list_id,
                    title=wanted["title"],
                    duration=wanted["durationSeconds"],
                    audio=audio,
                )
            if spec.get("kind") == "noop":
                return
            if document is not None:
                await event.reply_document(
                    document,
                    caption=spec["replyDocument"].get("caption"),
                    origin_update_id=spec.get("originUpdateId"),
                )
                return
            # No mentions at all when the message had none: the SDK must not
            # send the key empty (G12).
            mentions = (
                {m.name: m.user_id for m in event.message.mentions}
                if spec.get("mentionBack")
                else None
            )
            # Built with the SDK's helpers, as an author would; a keyboard the
            # server would refuse raises here, before any request (G18).
            reply_markup = _build_keyboard(spec["replyKeyboard"]) if spec.get("replyKeyboard") else None
            await event.reply(
                spec.get("replyText") or event.message.text,
                mentions=mentions,
                reply_markup=reply_markup,
                origin_update_id=spec.get("originUpdateId"),
                inbox_id=spec.get("replyInboxId"),
                lang=spec.get("replyLang"),
            )

        if spec.get("recordCallbacks") or spec.get("answerCallback") or spec.get("editCallback") is not None:

            @self._bot.on_callback_query
            async def tapped(event: CallbackEvent) -> None:
                query = event.callback_query
                if spec.get("recordCallbacks"):
                    from_user: dict[str, Any] = {
                        "id": query.from_user.id,
                        "name": query.from_user.name,
                        "is_bot": query.from_user.is_bot is True,
                    }
                    if query.from_user.username is not None:
                        from_user["username"] = query.from_user.username
                    self.callbacks_seen.append(
                        {
                            "updateId": event.update.update_id,
                            "id": query.id,
                            "data": query.data,
                            "from": from_user,
                            "message": _wire_callback_message(query.message) if query.message else None,
                        }
                    )
                answer = spec.get("answerCallback")
                if answer:
                    await event.answer(answer.get("text"), show_alert=answer.get("showAlert", False))
                edit = spec.get("editCallback")
                if edit is not None:
                    markup = _build_keyboard(edit["keyboard"]) if edit.get("keyboard") else None
                    if "text" in edit:
                        await event.edit_text(edit["text"], reply_markup=markup)
                    else:
                        await event.edit_reply_markup(markup)

        if spec.get("recordAttachments"):

            @self._bot.on_attachment
            async def record(event: Event) -> None:
                attachments = []
                for attachment in event.message.attachments:
                    seen = _wire_attachment(attachment)
                    if spec.get("downloadAttachments"):
                        seen["downloadedBytes"] = await _count_bytes(self._bot, attachment)
                    attachments.append(seen)
                # Back into wire names, so the case compares one shape across
                # languages (SCHEMA.md, attachmentsSeen).
                self.attachments_seen.append(
                    {
                        "updateId": event.update.update_id,
                        "text": event.message.text,
                        "caption": event.message.caption,
                        "attachmentsTruncated": event.message.attachments_truncated,
                        "attachments": attachments,
                    }
                )

        for name, reply_text in (spec.get("commands") or {}).items():
            self._bot.command(name)(_replying(reply_text))

        self._bot.on_error(self._record)

    async def _call_bot(self, event: Event, call: dict[str, Any]) -> None:
        """Make one organization-bot call and record its result in wire names (SCHEMA.md, ``callsSeen``)."""
        method = call["method"]
        result: dict[str, Any]
        if method == "findChats":
            chats = await self._bot.find_chats(email=call.get("email"), phone=call.get("phone"))
            result = {"chats": [_wire_chat(c) for c in chats]}
        else:
            options: dict[str, Any] = {
                "inbox_id": call.get("inbox_id"),
                "suggested_reply": bool(call.get("suggested_reply")),
                "origin_update_id": call.get("origin_update_id"),
            }
            if method == "note":
                note = await event.note(call.get("text") or "", **options)
            else:
                note = await self._bot.client.send_note(
                    chat_id=call.get("chat_id") or event.chat_id, text=call.get("text") or "", **options
                )
            result = {"note_id": note.note_id, "chat": _wire_chat(note.chat)}
        self.calls_seen.append({"updateId": event.update.update_id, "method": method, "result": result})

    async def _call_my_commands(self, call: dict[str, Any]) -> None:
        """Through the bot's methods, which retry the transient, as an author would (G19)."""
        scope = BotCommandScope(call["scope"]["type"]) if call.get("scope") else None
        language_code = call.get("language_code")
        method = call["method"]
        if method == "setMyCommands":
            commands = [BotCommand(c["command"], c["description"]) for c in call.get("commands") or []]
            await self._bot.set_my_commands(commands, scope=scope, language_code=language_code)
        elif method == "getMyCommands":
            found = await self._bot.get_my_commands(scope=scope, language_code=language_code)
            self.commands_seen.append([{"command": c.command, "description": c.description} for c in found])
        else:
            await self._bot.delete_my_commands(scope=scope, language_code=language_code)

    async def start(self) -> None:
        self._task = asyncio.create_task(self._run())

    async def _run(self) -> None:
        try:
            await self._bot.run()
        except asyncio.CancelledError:
            raise
        except Exception as error:  # noqa: BLE001 - terminal, by contract
            self.stopped_itself = True
            # A terminal failure is also an error the caller sees: cases assert
            # on it by position in `errors`, so hiding it would make those
            # assertions untestable.
            self._record(error)

    async def start_again(self) -> BaseException | None:
        """Await run() directly instead of spawning a second task.

        A bot that is already running raises before it awaits anything, which is
        the answer this asks for; one that is not would block, so this is only
        ever called after start() has taken hold.
        """
        try:
            await self._bot.run()
        except Exception as error:  # noqa: BLE001
            return error
        return None

    async def stop(self) -> None:
        if self._task is not None:
            self._task.cancel()
            try:
                await self._task
            except (asyncio.CancelledError, Exception):  # noqa: BLE001
                pass
        await self._bot.aclose()
        if self._scratch is not None:
            shutil.rmtree(self._scratch, ignore_errors=True)

    def _record(self, error: BaseException) -> None:
        code = error.code if isinstance(error, APIError) else None
        self.errors.append(ReportedError(message=str(error), code=code))


def _record_message(update_id: int, m: BotMessage) -> dict[str, Any]:
    """What the text handler received, back in wire names, so the case compares
    one shape across languages (SCHEMA.md, ``messagesSeen``). An optional field
    is in the record only when the SDK exposes it."""
    chat: dict[str, Any] = {"id": m.chat.id, "type": m.chat.type}
    if m.chat.title is not None:
        chat["title"] = m.chat.title
    if m.chat.surface is not None:
        chat["surface"] = m.chat.surface
    sender: dict[str, Any] = {"id": m.from_user.id, "name": m.from_user.name}
    if m.from_user.is_bot is not None:
        sender["is_bot"] = m.from_user.is_bot
    if m.from_user.username is not None:
        sender["username"] = m.from_user.username
    if m.from_user.email is not None:
        sender["email"] = m.from_user.email
    record: dict[str, Any] = {"updateId": update_id, "text": m.text, "chat": chat, "from": sender}
    if m.inbox_id is not None:
        record["inbox_id"] = m.inbox_id
    if m.is_note:
        record["is_note"] = True
    if m.has_attachments:
        record["has_attachments"] = True
    return record


def _wire_chat(c: Chat) -> dict[str, Any]:
    wire: dict[str, Any] = {"id": c.id, "type": c.type}
    if c.title is not None:
        wire["title"] = c.title
    if c.surface is not None:
        wire["surface"] = c.surface
    return wire


def _wire_callback_message(message: BotMessage) -> dict[str, Any]:
    return {
        "message_id": message.message_id,
        "chat_id": message.chat.id,
        "text": message.text,
        "reply_markup": _wire_keyboard(message.reply_markup) if message.reply_markup else None,
    }


def _wire_keyboard(markup: InlineKeyboardMarkup) -> dict[str, Any]:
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


def _wire_attachment(a: Attachment) -> dict[str, Any]:
    wire: dict[str, Any] = {
        "file_id": a.file_id,
        "kind": a.kind,
        "file_name": a.file_name,
        "mime_type": a.mime_type,
        "file_size": a.file_size,
        "url": a.url,
    }
    for name in ("width", "height", "duration"):
        value = getattr(a, name)
        if value is not None:
            wire[name] = value
    return wire


async def _count_bytes(bot: Bot, attachment: Attachment) -> int:
    total = 0
    async with bot.client.download(attachment) as chunks:
        async for chunk in chunks:
            total += len(chunk)
    return total


def _replying(text: str):  # noqa: ANN202 - a handler factory
    async def handle(event: Event) -> None:
        await event.reply(text)

    return handle


def factory(options: BotOptions) -> BotUnderTest:
    return SDKBot(options)


def _build_keyboard(rows: list[list[dict[str, str]]]) -> InlineKeyboardMarkup:
    """Built with the SDK's helpers, as an author would (G18)."""
    return inline_keyboard(
        *(
            [
                url_button(b["text"], b["url"]) if "url" in b else callback_button(b["text"], b.get("callback_data", ""))
                for b in row
            ]
            for row in rows
        )
    )
