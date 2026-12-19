/**
 * Binds @chasky/botsmith-sdk to the conformance runner.
 *
 * It lives here and not in src/ on purpose: it is test scaffolding, and the
 * publishable package must not carry it (R-C/R-D in §6 of the contract).
 */
import { mkdtempSync, rmSync, truncateSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createBot, type Bot, type Context } from "../src/bot.js";
import { fileFromPath } from "../src/files.js";
import { ChaskyApiError } from "../src/errors.js";
import { callbackButton, inlineKeyboard, urlButton } from "../src/keyboard.js";
import { polling } from "../src/polling.js";
import type { Attachment, BotMessage, Chat, InlineKeyboardMarkup } from "../src/types.js";
import type { BotFactory, BotUnderTest, BotUnderTestOptions, ReportedError } from "./adapter.js";
import type { BotCall, Json, MyCommandsCall } from "./types.js";

class SdkBotUnderTest implements BotUnderTest {
  private readonly bot: Bot;

  stoppedItself = false;
  readonly handlerRuns = new Map<number, number>();
  readonly errors: ReportedError[] = [];
  readonly warnings: string[] = [];
  readonly attachmentsSeen: Json[] = [];
  readonly historySeen: { updateId: number; messageIds: string[] }[] = [];
  readonly messagesSeen: Json[] = [];
  readonly callbacksSeen: Json[] = [];
  readonly commandsSeen: Json[] = [];
  readonly callsSeen: Json[] = [];
  private readonly scratch: string | undefined;

  constructor(options: BotUnderTestOptions) {
    const spec = options.handler;
    let documentPath: string | undefined;
    let audioPath: string | undefined;
    if (spec.replyDocument || spec.audioList) {
      const scratch = mkdtempSync(join(tmpdir(), "botsmith-conformance-"));
      this.scratch = scratch;
      // Sparse: the size is what the case is about, and a 100 MB file of holes
      // costs no disk and no time to create.
      const sparse = (file: { fileName: string; bytes: number }): string => {
        const path = join(scratch, file.fileName);
        writeFileSync(path, "");
        truncateSync(path, file.bytes);
        return path;
      };
      if (spec.replyDocument) documentPath = sparse(spec.replyDocument);
      if (spec.audioList) audioPath = sparse(spec.audioList);
    }

    this.bot = createBot({
      token: options.token,
      baseUrl: options.baseUrl,
      transport: polling({
        limit: options.limit,
        timeoutSeconds: options.timeoutSeconds,
        // Short so a case that exercises a retry finishes inside its timeout.
        retryBaseMs: 20,
        retryMaxMs: 200,
        pausedRetryMs: 20,
      }),
      onWarning: (message) => this.warnings.push(message),
      allowInsecureTransport: true, // the fake server is plain http on loopback
    });

    // Counted in the catch-all hook, so an update kind the SDK has no type for
    // is counted too (G10).
    this.bot.on("update", (update) => {
      this.handlerRuns.set(update.updateId, (this.handlerRuns.get(update.updateId) ?? 0) + 1);
    });
    this.bot.on("text", async (ctx) => {
      const id = ctx.update.updateId;
      if (spec.throwOnUpdateIds?.includes(id)) throw new Error(`handler failed on update ${id}`);
      if (spec.recordMessages) this.messagesSeen.push(recordMessage(id, ctx.message));
      if (spec.readHistory) {
        const messageIds: string[] = [];
        for await (const page of ctx.history({ limit: spec.readHistory.limit })) {
          messageIds.push(...page.messages.map((m) => m.messageId));
        }
        this.historySeen.push({ updateId: id, messageIds });
      }
      if (spec.react !== undefined) await ctx.react(spec.react);
      for (const call of spec.myCommands ?? []) {
        // Each call on its own: a refused one is reported and the next still runs.
        try {
          await this.callMyCommands(call);
        } catch (error) {
          this.errors.push(toReported(error));
        }
      }
      for (const call of spec.calls ?? []) {
        // As with myCommands: a refused call is reported and the next runs.
        try {
          await this.callBot(ctx, id, call);
        } catch (error) {
          this.errors.push(toReported(error));
        }
      }
      if (spec.audioList && audioPath) {
        const { name, title, durationSeconds, fileName } = spec.audioList;
        const list = await ctx.createAudioList(name);
        await ctx.addAudioToList({
          listId: list.listId,
          title,
          duration: durationSeconds,
          audio: fileFromPath(audioPath, fileName),
        });
      }
      if (spec.kind === "noop") return;
      if (spec.replyDocument && documentPath) {
        const { fileName, caption } = spec.replyDocument;
        await ctx.replyWithDocument(fileFromPath(documentPath, fileName), {
          ...(caption ? { caption } : {}),
          ...(spec.originUpdateId ? { originUpdateId: spec.originUpdateId } : {}),
        });
        return;
      }
      const mentions = spec.mentionBack
        ? Object.fromEntries((ctx.message.mentions ?? []).map((m) => [m.name, m.userId]))
        : undefined;
      // Built with the SDK's helpers, as an author would; a keyboard the
      // server would refuse throws here, before any request (G18).
      const replyMarkup = spec.replyKeyboard ? buildKeyboard(spec.replyKeyboard) : undefined;
      await ctx.reply(spec.replyText ?? ctx.message.text, {
        ...(mentions ? { mentions } : {}),
        ...(replyMarkup ? { replyMarkup } : {}),
        ...(spec.originUpdateId ? { originUpdateId: spec.originUpdateId } : {}),
        ...(spec.replyInboxId ? { inboxId: spec.replyInboxId } : {}),
        ...(spec.replyLang ? { lang: spec.replyLang } : {}),
      });
    });

    if (spec.recordAttachments) {
      this.bot.on("attachment", async (ctx) => {
        const attachments: Json[] = [];
        for (const attachment of ctx.message.attachments ?? []) {
          const seen = wireAttachment(attachment);
          if (spec.downloadAttachments) seen["downloadedBytes"] = await countBytes(await ctx.client.download(attachment));
          attachments.push(seen);
        }
        // Back into wire names, so the case can compare one shape across
        // languages (SCHEMA.md, attachmentsSeen).
        this.attachmentsSeen.push({
          updateId: ctx.update.updateId,
          text: ctx.message.text,
          caption: ctx.message.caption ?? "",
          attachmentsTruncated: ctx.message.attachmentsTruncated ?? false,
          attachments,
        });
      });
    }

    if (spec.recordCallbacks || spec.answerCallback || spec.editCallback) {
      this.bot.on("callback_query", async (ctx) => {
        const query = ctx.callbackQuery;
        if (spec.recordCallbacks) {
          const from: Record<string, Json> = { id: query.from.id, name: query.from.name, is_bot: query.from.isBot ?? false };
          if (query.from.username !== undefined) from.username = query.from.username;
          this.callbacksSeen.push({
            updateId: ctx.update.updateId,
            id: query.id,
            data: query.data,
            from,
            message: query.message ? wireCallbackMessage(query.message) : null,
          });
        }
        if (spec.answerCallback) await ctx.answer(spec.answerCallback);
        const edit = spec.editCallback;
        if (edit) {
          const replyMarkup = edit.keyboard ? buildKeyboard(edit.keyboard) : undefined;
          if (edit.text !== undefined) await ctx.editText(edit.text, replyMarkup ? { replyMarkup } : {});
          else await ctx.editReplyMarkup(replyMarkup);
        }
      });
    }

    for (const [name, text] of Object.entries(spec.commands ?? {})) {
      this.bot.command(name, async (ctx) => {
        await ctx.reply(text);
      });
    }

    this.bot.onError((error) => this.errors.push(toReported(error)));
    this.bot.onFatal((error) => {
      // A fatal is also an error the author sees: cases assert on it by position
      // in `errors`, and hiding it here would make those assertions untestable.
      this.errors.push(toReported(error));
      this.stoppedItself = true;
    });
  }

  /** Through the bot's methods, which retry the transient, as an author would (G19). */
  /** Makes one organization-bot call and records its result in wire names (SCHEMA.md, `callsSeen`). */
  private async callBot(ctx: Context, updateId: number, call: BotCall): Promise<void> {
    let result: Json;
    if (call.method === "findChats") {
      const chats = await this.bot.findChats({
        ...(call.email !== undefined ? { email: call.email } : {}),
        ...(call.phone !== undefined ? { phone: call.phone } : {}),
      });
      result = { chats: chats.map(wireChat) };
    } else {
      const options = {
        ...(call.inbox_id ? { inboxId: call.inbox_id } : {}),
        ...(call.suggested_reply ? { suggestedReply: true } : {}),
        ...(call.origin_update_id ? { originUpdateId: call.origin_update_id } : {}),
      };
      const note =
        call.method === "note"
          ? await ctx.note(call.text ?? "", options)
          : await this.bot.client.sendNote({ chatId: call.chat_id ?? ctx.chatId, text: call.text ?? "", ...options });
      result = { note_id: note.noteId, chat: wireChat(note.chat) };
    }
    this.callsSeen.push({ updateId, method: call.method, result });
  }

  private async callMyCommands(call: MyCommandsCall): Promise<void> {
    const options = {
      ...(call.scope ? { scope: call.scope } : {}),
      ...(call.language_code !== undefined ? { languageCode: call.language_code } : {}),
    };
    if (call.method === "setMyCommands") {
      await this.bot.setMyCommands(call.commands ?? [], options);
    } else if (call.method === "getMyCommands") {
      const commands = await this.bot.getMyCommands(options);
      this.commandsSeen.push(commands.map((c) => ({ command: c.command, description: c.description })));
    } else {
      await this.bot.deleteMyCommands(options);
    }
  }

  start(): Promise<void> {
    // Deliberately not caught: a second start() must reject, and the runner
    // needs to see it reject (G1).
    return this.bot.start();
  }

  async stop(): Promise<void> {
    await this.bot.stop();
    if (this.scratch) rmSync(this.scratch, { recursive: true, force: true });
  }
}

/**
 * What the text handler received, back in wire names, so the case compares one
 * shape across languages (SCHEMA.md, `messagesSeen`). An optional field is in
 * the record only when the SDK exposes it.
 */
function recordMessage(updateId: number, m: BotMessage): Json {
  const chat: Record<string, Json> = { id: m.chat.id, type: m.chat.type };
  if (m.chat.title !== undefined) chat["title"] = m.chat.title;
  if (m.chat.surface !== undefined) chat["surface"] = m.chat.surface;
  const from: Record<string, Json> = { id: m.from.id, name: m.from.name };
  if (m.from.isBot !== undefined) from["is_bot"] = m.from.isBot;
  if (m.from.username !== undefined) from["username"] = m.from.username;
  if (m.from.email !== undefined) from["email"] = m.from.email;
  const record: Record<string, Json> = { updateId, text: m.text, chat, from };
  if (m.inboxId !== undefined) record["inbox_id"] = m.inboxId;
  if (m.isNote) record["is_note"] = true;
  if (m.hasAttachments) record["has_attachments"] = true;
  return record;
}

function wireChat(c: Chat): Json {
  const wire: Record<string, Json> = { id: c.id, type: c.type };
  if (c.title !== undefined) wire["title"] = c.title;
  if (c.surface !== undefined) wire["surface"] = c.surface;
  return wire;
}

function wireAttachment(a: Attachment): Record<string, Json> {
  const wire: Record<string, Json> = {
    file_id: a.fileId,
    kind: a.kind,
    file_name: a.fileName,
    mime_type: a.mimeType,
    file_size: a.fileSize,
    url: a.url,
  };
  if (a.width !== undefined) wire["width"] = a.width;
  if (a.height !== undefined) wire["height"] = a.height;
  if (a.duration !== undefined) wire["duration"] = a.duration;
  return wire;
}

/** Built with the SDK's helpers, as an author would (G18). */
function buildKeyboard(rows: { text: string; callback_data?: string; url?: string }[][]): InlineKeyboardMarkup {
  return inlineKeyboard(
    ...rows.map((row) => row.map((b) => (b.url !== undefined ? urlButton(b.text, b.url) : callbackButton(b.text, b.callback_data ?? "")))),
  );
}

function wireCallbackMessage(m: BotMessage): Json {
  return {
    message_id: m.messageId,
    chat_id: m.chat.id,
    text: m.text,
    reply_markup: m.replyMarkup ? wireKeyboard(m.replyMarkup) : null,
  };
}

function wireKeyboard(markup: InlineKeyboardMarkup): Json {
  return {
    inline_keyboard: markup.inlineKeyboard.map((row) =>
      row.map((b) => {
        const wire: Record<string, Json> = { text: b.text };
        if (b.callbackData !== undefined) wire["callback_data"] = b.callbackData;
        if (b.url !== undefined) wire["url"] = b.url;
        return wire;
      }),
    ),
  };
}

async function countBytes(stream: ReadableStream<Uint8Array>): Promise<number> {
  let total = 0;
  for await (const chunk of stream) total += chunk.byteLength;
  return total;
}

function toReported(error: unknown): ReportedError {
  if (error instanceof ChaskyApiError) return { code: error.code, message: error.message };
  return { message: error instanceof Error ? error.message : String(error) };
}

export const factory: BotFactory = {
  create: (options) => new SdkBotUnderTest(options),
};
