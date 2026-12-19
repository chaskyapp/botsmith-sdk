import { commandContextBody, validateCommandContext, validateCommands } from "./commands.js";
import { ChaskyApiError, ChaskyDownloadError, ChaskyTransportError, ChaskyUsageError } from "./errors.js";
import { MAX_AUDIO_BYTES, MAX_DOCUMENT_BYTES, multipartBody, type InputFile } from "./files.js";
import { fromWireKeyboard, toWireKeyboard, validateKeyboard } from "./keyboard.js";
import { reactionFor } from "./reactions.js";
import { redactError, tokenSegment } from "./redact.js";
import type {
  Attachment,
  BotCommand,
  BotCommandScope,
  Audio,
  AudioList,
  BotIdentity,
  BotMessage,
  BotUser,
  CallbackQuery,
  Chat,
  ChatHistoryPage,
  ChatMemberState,
  ChatAction,
  ChatID,
  Envelope,
  InlineKeyboardMarkup,
  MessageID,
  Note,
  Update,
  UserID,
  WebhookInfo,
  WireAttachment,
  WireBotMessage,
  WireChat,
  WireChatHistory,
  WireMemberState,
  WireNote,
  WireUpdate,
  WireUser,
  WireWebhookInfo,
} from "./types.js";

/**
 * Server maximums, hardcoded because the server does not publish them yet
 * (request S3 in §13). When it does, these become a fallback.
 */
export const MAX_LIMIT = 100;
export const MAX_TIMEOUT_SECONDS = 30;
/** getChatHistory's page ceiling; the server's default page is 50. */
export const MAX_HISTORY_LIMIT = 100;

export const DEFAULT_BASE_URL = "https://apiserver.chasky.io/api/v1";

export interface ChaskyBotClientOptions {
  token: string;
  baseUrl?: string | undefined;
  fetch?: typeof globalThis.fetch | undefined;
  onWarning?: ((message: string) => void) | undefined;
  /** Opt out of the plaintext-transport warning (D8). */
  allowInsecureTransport?: boolean | undefined;
}

export interface GetUpdatesParams {
  offset?: number | undefined;
  limit?: number | undefined;
  timeoutSeconds?: number | undefined;
}

export interface SendMessageParams {
  chatId: ChatID;
  text: string;
  replyToMessageId?: MessageID | undefined;
  /**
   * `{ "<name as it appears in text>": "<user id>" }`. Only active people of the
   * chat, at most 20; otherwise the server answers 400 and writes nothing.
   */
  mentions?: Record<string, UserID> | undefined;
  /**
   * Buttons under the message. Refused before any request when the server
   * would refuse it (G18); build it with `inlineKeyboard`.
   */
  replyMarkup?: InlineKeyboardMarkup | undefined;
  /**
   * The update this message answers. Only an organization bot uses it, and only
   * when set: the SDK never fills it in from the event. A positive integer;
   * `0` leaves it out, anything else is refused before any request.
   */
  originUpdateId?: number | undefined;
  /**
   * The inbox of an `inbox:conv:` chat, which the server requires there (400
   * INBOX_ID_REQUIRED) and ignores elsewhere. Sent only when set.
   */
  inboxId?: string | undefined;
  /**
   * The language of the footer the server appends to a reply an organization
   * bot sends to an external customer (inbox or Maildesk): `"es"` or `"en"`;
   * anything else, or nothing, is Spanish. Sent only when set and never checked
   * here.
   */
  lang?: string | undefined;
}

/** An internal note, or a draft reply, in an organization's inbox or Maildesk chat. */
export interface SendNoteParams {
  chatId: ChatID;
  /** Up to 4000 characters, checked by the server. */
  text: string;
  /** Required by the server on an `inbox:conv:` chat; ignored on `inbox:thread:` and Maildesk. */
  inboxId?: string | undefined;
  /** As in sendMessage. */
  originUpdateId?: number | undefined;
  /**
   * Marks the note as a draft reply a member can send to the customer. It
   * needs external bots allowed and the `writeExternal` capability. Sent only
   * when true.
   */
  suggestedReply?: boolean | undefined;
}

/** Looks a customer up. Exactly one of `email` and `phone`. */
export interface FindChatsParams {
  email?: string | undefined;
  phone?: string | undefined;
}

export interface CreateAudioListParams {
  /** The message that asked for the list; its sender owns it. */
  messageId: MessageID;
  /** Up to 60 characters. */
  name: string;
}

export interface AddAudioToListParams {
  listId: string;
  /** Up to 120 characters. */
  title: string;
  /** Length of the audio in seconds, declared by the bot; rounded up. */
  duration: number;
  /** Built like a document's file. The server reads the format from the bytes. */
  audio: InputFile;
}

export interface SendDocumentParams {
  chatId: ChatID;
  document: InputFile;
  /** Up to 1024 characters. */
  caption?: string | undefined;
  replyToMessageId?: MessageID | undefined;
  /** As in sendMessage, naming people as they appear in `caption`. */
  mentions?: Record<string, UserID> | undefined;
  /** As in sendMessage. */
  replyMarkup?: InlineKeyboardMarkup | undefined;
  /** As in sendMessage; it goes as a text field of the form. */
  originUpdateId?: number | undefined;
}

export interface AnswerCallbackQueryParams {
  callbackQueryId: string;
  /** Shown only to the person who tapped. Up to 200 characters; omit to just end the loading state. */
  text?: string | undefined;
  /** A dialog with a button to close it, instead of a brief notice. */
  showAlert?: boolean | undefined;
}

export interface EditMessageTextParams {
  chatId: ChatID;
  messageId: MessageID;
  /** The new text, with the rules of sendMessage. The message's mentions do not change. */
  text: string;
  /**
   * The keyboard the message keeps. Omit it to **remove** the keyboard, as in
   * Telegram: an edit that should keep the buttons has to send them again.
   */
  replyMarkup?: InlineKeyboardMarkup | undefined;
}

export interface EditMessageReplyMarkupParams {
  chatId: ChatID;
  messageId: MessageID;
  /** The new keyboard. Omit it to remove the keyboard. */
  replyMarkup?: InlineKeyboardMarkup | undefined;
}

/** What getMyCommands and deleteMyCommands accept: both reserved, default only. */
export interface MyCommandsParams {
  /** Only `{ type: "default" }`, or leave it out. */
  scope?: BotCommandScope | undefined;
  /** Only `""`, or leave it out. */
  languageCode?: string | undefined;
}

export interface SetMyCommandsParams extends MyCommandsParams {
  /** The whole menu, in the order people see it; it replaces the one before. `[]` clears it. */
  commands: readonly BotCommand[];
}

/** The server's ceiling for answerCallbackQuery's `text`, in characters. */
export const MAX_CALLBACK_ANSWER_CHARACTERS = 200;

export interface GetChatHistoryParams {
  chatId: ChatID;
  /** The cursor: the page starts just before this message, of the same chat. */
  beforeMessageId?: MessageID | undefined;
  /** 1 to 100; above 100 is clamped with a warning. The server's default is 50. */
  limit?: number | undefined;
}

export interface SetMessageReactionParams {
  chatId: ChatID;
  messageId: MessageID;
  /**
   * An emoji (`"👍"`), a canonical key (`"0x1F44D"`), or `""` to remove the
   * bot's reaction. Converted with `reactionKey` before sending (G17).
   */
  reaction: string;
  /** As in sendMessage: the update this reaction answers. */
  originUpdateId?: number | undefined;
}

/** A 1:1 wrapper over the four methods. No loop, no state beyond configuration. */
export class ChaskyBotClient {
  private readonly token: string;
  private readonly baseUrl: string;
  private readonly doFetch: typeof globalThis.fetch;
  private readonly warn: (message: string) => void;

  constructor(options: ChaskyBotClientOptions) {
    if (!options.token) throw new ChaskyUsageError("a bot token is required");
    this.token = options.token;
    this.baseUrl = (options.baseUrl ?? DEFAULT_BASE_URL).replace(/\/+$/, "");
    this.doFetch = options.fetch ?? globalThis.fetch;
    this.warn = options.onWarning ?? (() => {});

    // D8: warn ONCE, at construction. A warning per poll is noise that ends up
    // filtered out of a grep, which is the same as no warning at all.
    if (!options.allowInsecureTransport && isInsecure(this.baseUrl)) {
      this.warn(
        `baseUrl uses plaintext http:// to a non-loopback host. The bot token travels ` +
          `in the URL PATH, so every proxy on the way writes it down. Use https://, or ` +
          `pass allowInsecureTransport: true to accept this.`,
      );
    }
  }

  async getMe(signal?: AbortSignal): Promise<BotIdentity> {
    const raw = await this.call<{ id: string; username: string; first_name?: string; display_name?: string }>(
      "getMe",
      {},
      { signal },
    );
    return {
      id: raw.id,
      isBot: true,
      username: raw.username,
      // Prefer display_name if the server ever adds it (S2), fall back to today's.
      displayName: raw.display_name ?? raw.first_name ?? "",
    };
  }

  async getUpdates(params: GetUpdatesParams = {}, signal?: AbortSignal): Promise<Update[]> {
    const body = {
      offset: params.offset ?? 0,
      limit: this.clampLimit(params.limit),
      timeout: this.clampTimeout(params.timeoutSeconds),
    };
    const raw = await this.call<WireUpdate[]>("getUpdates", body, { signal });
    // A missing or malformed result is an empty batch, never a crash: the poll
    // loop must survive a server that answers something unexpected.
    return Array.isArray(raw) ? raw.map(toUpdate) : [];
  }

  async sendMessage(
    params: SendMessageParams,
    options: { idempotencyKey?: string | undefined; signal?: AbortSignal | undefined } = {},
  ): Promise<BotMessage> {
    if (!params.text) throw new ChaskyUsageError("sendMessage requires a non-empty text");
    const origin = originUpdateId("sendMessage", params.originUpdateId);
    const body: Record<string, unknown> = { chat_id: params.chatId, text: params.text };
    if (params.replyToMessageId !== undefined) body["reply_to_message_id"] = params.replyToMessageId;
    if (origin !== undefined) body["origin_update_id"] = origin;
    if (params.inboxId) body["inbox_id"] = params.inboxId;
    if (params.lang) body["lang"] = params.lang;
    // Only when there is something to send: the server rejects a null (M1, G12).
    if (params.mentions && Object.keys(params.mentions).length > 0) body["mentions"] = params.mentions;
    if (params.replyMarkup !== undefined) {
      validateKeyboard(params.replyMarkup);
      body["reply_markup"] = toWireKeyboard(params.replyMarkup);
    }

    const headers: Record<string, string> = {};
    if (options.idempotencyKey) headers["Idempotency-Key"] = options.idempotencyKey;

    const raw = await this.call<WireBotMessage>("sendMessage", body, { headers, signal: options.signal });
    return toBotMessage(raw);
  }

  /**
   * Sends a file, streamed as multipart with its length (G15).
   *
   * A file over 100 MB, or empty, is refused here without a request. The
   * server detects the type from the bytes; the name is only what people see.
   * Each call reads `document` once from its start, so a retry with the same
   * `idempotencyKey` sends the whole file again.
   */
  /**
   * Leaves an internal note in an inbox or Maildesk chat. Only an organization
   * bot can: a personal token is answered 400 BAD_REQUEST, and an Atria chat is
   * 400 METHOD_NOT_SUPPORTED_ON_SURFACE.
   *
   * The server has no Idempotency-Key for notes, so a second request is a
   * second note. Nothing in this SDK resends one: a transient failure is thrown
   * as it is, and whether the note arrived is for the author to check
   * (`ctx.note` behaves the same).
   */
  async sendNote(params: SendNoteParams, signal?: AbortSignal): Promise<Note> {
    if (!params.text) throw new ChaskyUsageError("sendNote requires a non-empty text");
    const origin = originUpdateId("sendNote", params.originUpdateId);
    const body: Record<string, unknown> = { chat_id: params.chatId, text: params.text };
    if (params.inboxId) body["inbox_id"] = params.inboxId;
    if (origin !== undefined) body["origin_update_id"] = origin;
    if (params.suggestedReply) body["suggested_reply"] = true;
    const raw = await this.call<WireNote>("sendNote", body, { signal });
    return { noteId: raw.note_id, chat: toChat(raw.chat) };
  }

  /**
   * Lists the chats of the organization that belong to a customer, at most 20,
   * as the id, the type and the surface and never a name, an email or a phone.
   * Only an organization bot can. It is a read, so the retrying `bot.findChats`
   * is safe; this raw call does not retry. Both or neither of `email` and
   * `phone` is refused before any request. The server normalizes the values, so
   * nothing else is checked here.
   */
  async findChats(params: FindChatsParams, signal?: AbortSignal): Promise<Chat[]> {
    if (Boolean(params.email) === Boolean(params.phone)) {
      throw new ChaskyUsageError("findChats requires exactly one of email and phone");
    }
    const body = params.email ? { email: params.email } : { phone: params.phone };
    const raw = await this.call<{ chats?: WireChat[] }>("findChats", body, { signal });
    return (raw.chats ?? []).map(toChat);
  }

  /**
   * Creates an audio list for whoever sent `messageId`: a message a person
   * wrote to this bot in the last 24 hours, in the private chat or as a mention
   * or a reply to it in a group. A bot cannot name anyone else as the owner.
   * One message gives one list, so the same call again answers the list already
   * made. An older message is 400 MESSAGE_TOO_OLD; one not addressed to the bot
   * is 404 MESSAGE_NOT_FOUND. Personal bots only.
   */
  async createAudioList(params: CreateAudioListParams, signal?: AbortSignal): Promise<AudioList> {
    if (!params.messageId) throw new ChaskyUsageError("createAudioList requires a messageId");
    if (!params.name?.trim()) throw new ChaskyUsageError("createAudioList requires a non-empty name");
    const raw = await this.call<{ list_id: string; name: string; owner_id: string }>(
      "createAudioList",
      { message_id: params.messageId, name: params.name },
      { signal },
    );
    return { listId: raw.list_id, name: raw.name, ownerId: raw.owner_id };
  }

  /**
   * Uploads an audio (m4a, mp3, aac or wav, up to 25 MB) into a list that
   * authorizes this bot, streamed like a document. It counts against the space
   * of the list's owner. A shared list takes no audio from a bot: 403
   * AUDIO_LIST_SHARED. A list that does not authorize the bot, or does not
   * exist, is 404 AUDIO_LIST_NOT_FOUND.
   */
  async addAudioToList(
    params: AddAudioToListParams,
    options: { idempotencyKey?: string | undefined; signal?: AbortSignal | undefined } = {},
  ): Promise<Audio> {
    if (!params.listId) throw new ChaskyUsageError("addAudioToList requires a listId");
    if (!params.title?.trim()) throw new ChaskyUsageError("addAudioToList requires a non-empty title");
    if (!Number.isFinite(params.duration) || params.duration <= 0) {
      throw new ChaskyUsageError(`addAudioToList requires a positive duration in seconds, got ${params.duration}`);
    }
    const size = await params.audio.size();
    if (size > MAX_AUDIO_BYTES) {
      throw new ChaskyUsageError(
        `AUDIO_TOO_LARGE: ${params.audio.fileName} is ${size} bytes; the limit is ${MAX_AUDIO_BYTES} (25 MB)`,
      );
    }
    if (size <= 0) throw new ChaskyUsageError(`FILE_REQUIRED: ${params.audio.fileName} is empty`);

    const fields = { list_id: params.listId, title: params.title, duration: String(Math.ceil(params.duration)) };
    const multipart = multipartBody(fields, params.audio, size, "audio");
    const headers: Record<string, string> = {
      "content-type": multipart.contentType,
      "content-length": String(multipart.length),
    };
    if (options.idempotencyKey) headers["Idempotency-Key"] = options.idempotencyKey;
    const raw = await this.call<{
      track_id: string;
      list_id: string;
      title: string;
      duration: number;
      mime_type: string;
      file_size: number;
    }>("addAudioToList", multipart.body, { headers, signal: options.signal });
    return {
      trackId: raw.track_id,
      listId: raw.list_id,
      title: raw.title,
      duration: raw.duration,
      mimeType: raw.mime_type,
      fileSize: raw.file_size,
    };
  }

  async sendDocument(
    params: SendDocumentParams,
    options: { idempotencyKey?: string | undefined; signal?: AbortSignal | undefined } = {},
  ): Promise<BotMessage> {
    const size = await params.document.size();
    if (size > MAX_DOCUMENT_BYTES) {
      throw new ChaskyUsageError(
        `FILE_TOO_LARGE: ${params.document.fileName} is ${size} bytes; the limit is ${MAX_DOCUMENT_BYTES} (100 MB)`,
      );
    }
    if (size <= 0) throw new ChaskyUsageError(`FILE_REQUIRED: ${params.document.fileName} is empty`);
    if (params.replyMarkup !== undefined) validateKeyboard(params.replyMarkup);
    const origin = originUpdateId("sendDocument", params.originUpdateId);

    const fields: Record<string, string> = { chat_id: params.chatId };
    if (origin !== undefined) fields["origin_update_id"] = String(origin);
    if (params.caption) fields["caption"] = params.caption;
    if (params.replyToMessageId !== undefined) fields["reply_to_message_id"] = params.replyToMessageId;
    // Only when there is something to send, as in sendMessage (G12).
    if (params.mentions && Object.keys(params.mentions).length > 0) fields["mentions"] = JSON.stringify(params.mentions);
    // A text field holding the JSON object, as with mentions.
    if (params.replyMarkup !== undefined) fields["reply_markup"] = JSON.stringify(toWireKeyboard(params.replyMarkup));
    const multipart = multipartBody(fields, params.document, size);

    const headers: Record<string, string> = {
      "content-type": multipart.contentType,
      "content-length": String(multipart.length),
    };
    if (options.idempotencyKey) headers["Idempotency-Key"] = options.idempotencyKey;
    const raw = await this.call<WireBotMessage>("sendDocument", multipart.body, { headers, signal: options.signal });
    return toBotMessage(raw);
  }

  /**
   * One page of a chat's history, newest first. Only chats where the bot is an
   * active member; in a group with history mode `since_join`, nothing from
   * before the bot joined. To walk every page, use `chatHistoryPages`.
   */
  async getChatHistory(params: GetChatHistoryParams, signal?: AbortSignal): Promise<ChatHistoryPage> {
    const body: Record<string, unknown> = { chat_id: params.chatId };
    if (params.beforeMessageId !== undefined) body["before_message_id"] = params.beforeMessageId;
    if (params.limit !== undefined) body["limit"] = this.clampHistoryLimit(params.limit);
    const raw = await this.call<WireChatHistory>("getChatHistory", body, { signal });
    return { messages: (raw?.messages ?? []).map(toBotMessage), hasMore: raw?.has_more === true };
  }

  /**
   * Walks a chat's history page by page, newest first, until the server says
   * there is nothing older (G16).
   *
   * The cursor of each request is the `messageId` of the last message of the
   * page before, exactly as it arrived (G9). A page shorter than `limit` is
   * not the end: only `hasMore` false is. Stop early by breaking out of the
   * loop; no request is made for a page that is not asked for.
   */
  async *chatHistoryPages(
    params: GetChatHistoryParams,
    signal?: AbortSignal,
  ): AsyncGenerator<ChatHistoryPage, void, undefined> {
    let before = params.beforeMessageId;
    for (;;) {
      const page = await this.getChatHistory({ chatId: params.chatId, beforeMessageId: before, limit: params.limit }, signal);
      yield page;
      if (!page.hasMore) return;
      const last = page.messages[page.messages.length - 1];
      if (!last) {
        // More remain but there is no message to continue from. Asking again
        // with the same cursor would loop forever on the same answer.
        this.warn("getChatHistory answered an empty page with has_more; the history cannot be read past it");
        return;
      }
      before = last.messageId;
    }
  }

  /**
   * Leaves the bot's reaction on a message, replacing the one it had; `""`
   * removes it. The bot keeps at most one per message, and asking for the one
   * it has changes nothing, so a retry is always safe.
   *
   * The reaction is converted to its code-point key here (`reactionKey`), and
   * refused before any request when it cannot be one (G17). An organization bot
   * (a `bsmt1_` token) sends the emoji itself instead: its server rejects a
   * `0x` key, so a canonical key is turned back into the emoji it names.
   */
  async setMessageReaction(params: SetMessageReactionParams, signal?: AbortSignal): Promise<true> {
    const reaction = reactionFor(this.token, params.reaction);
    const origin = originUpdateId("setMessageReaction", params.originUpdateId);
    await this.call<true>(
      "setMessageReaction",
      {
        chat_id: params.chatId,
        message_id: params.messageId,
        reaction,
        ...(origin !== undefined ? { origin_update_id: origin } : {}),
      },
      { signal },
    );
    return true;
  }

  /**
   * Answers a tap on a callback button (G18). The person who tapped sees
   * `text`, or only the end of the loading state without it.
   *
   * A tap is answered once: a second answer is 400
   * CALLBACK_QUERY_ALREADY_ANSWERED, and an unknown or expired id (15 minutes)
   * is 400 CALLBACK_QUERY_NOT_FOUND. Neither is worth retrying.
   */
  async answerCallbackQuery(params: AnswerCallbackQueryParams, signal?: AbortSignal): Promise<true> {
    if (!params.callbackQueryId) throw new ChaskyUsageError("answerCallbackQuery requires a callbackQueryId");
    const length = Array.from(params.text ?? "").length;
    if (length > MAX_CALLBACK_ANSWER_CHARACTERS) {
      throw new ChaskyUsageError(`TEXT_TOO_LONG: the answer is ${length} characters; the limit is ${MAX_CALLBACK_ANSWER_CHARACTERS}`);
    }
    const body: Record<string, unknown> = { callback_query_id: params.callbackQueryId };
    if (params.text) body["text"] = params.text;
    // Only when true: false is the server's default and a null is refused (M1).
    if (params.showAlert) body["show_alert"] = true;
    await this.call<true>("answerCallbackQuery", body, { signal });
    return true;
  }

  /**
   * Changes the text of one of the bot's messages, and its keyboard with it
   * (G18). Without `replyMarkup` the keyboard is removed: the field is left
   * out, never sent as a null or an empty keyboard. The message is marked as
   * edited for every member.
   *
   * 400 MESSAGE_NOT_CHANGED when the text and the keyboard are the ones it
   * already has, and 400 MESSAGE_CANT_BE_EDITED for a message with
   * attachments: neither is worth retrying.
   */
  async editMessageText(params: EditMessageTextParams, signal?: AbortSignal): Promise<BotMessage> {
    if (!params.text) throw new ChaskyUsageError("editMessageText requires a non-empty text");
    const body: Record<string, unknown> = { chat_id: params.chatId, message_id: params.messageId, text: params.text };
    if (params.replyMarkup !== undefined) {
      validateKeyboard(params.replyMarkup);
      body["reply_markup"] = toWireKeyboard(params.replyMarkup);
    }
    return toBotMessage(await this.call<WireBotMessage>("editMessageText", body, { signal }));
  }

  /**
   * Changes only the keyboard of one of the bot's messages (G18), with or
   * without attachments; the text stays and the message is not marked as
   * edited. Without `replyMarkup` the keyboard is removed.
   *
   * 400 MESSAGE_NOT_CHANGED when the keyboard is the one it already has, or
   * there is none to remove: not worth retrying.
   */
  async editMessageReplyMarkup(params: EditMessageReplyMarkupParams, signal?: AbortSignal): Promise<BotMessage> {
    const body: Record<string, unknown> = { chat_id: params.chatId, message_id: params.messageId };
    if (params.replyMarkup !== undefined) {
      validateKeyboard(params.replyMarkup);
      body["reply_markup"] = toWireKeyboard(params.replyMarkup);
    }
    return toBotMessage(await this.call<WireBotMessage>("editMessageReplyMarkup", body, { signal }));
  }

  /**
   * Replaces the bot's command menu (G19). The list is checked here first and
   * refused, before any request, when the server would refuse it
   * (`validateCommands`). `[]` clears the menu, like `deleteMyCommands`.
   *
   * Sending the list the server already has changes nothing and spends no
   * quota, so a bot can declare its menu on every start. A change has its own
   * quota (six in a row, then one every ten seconds); a 429 is thrown here and
   * retried by the runtime's `bot.setMyCommands`.
   */
  async setMyCommands(params: SetMyCommandsParams, signal?: AbortSignal): Promise<true> {
    validateCommandContext(params.scope, params.languageCode);
    validateCommands(params.commands);
    // Always present, also when empty: an absent list is a 400, only [] clears.
    const body = {
      commands: params.commands.map(({ command, description }) => ({ command, description })),
      ...commandContextBody(params.scope, params.languageCode),
    };
    await this.call<true>("setMyCommands", body, { signal });
    return true;
  }

  /** The bot's command menu in its declared order, or `[]` when it has none (G19). */
  async getMyCommands(params: MyCommandsParams = {}, signal?: AbortSignal): Promise<BotCommand[]> {
    validateCommandContext(params.scope, params.languageCode);
    const raw = await this.call<unknown>("getMyCommands", commandContextBody(params.scope, params.languageCode), { signal });
    // A missing or malformed result is no menu, never a crash.
    if (!Array.isArray(raw)) return [];
    return raw.map((c: { command?: unknown; description?: unknown } | null) => ({
      command: typeof c?.command === "string" ? c.command : "",
      description: typeof c?.description === "string" ? c.description : "",
    }));
  }

  /** Clears the bot's command menu. Clearing a menu it does not have changes nothing (G19). */
  async deleteMyCommands(params: MyCommandsParams = {}, signal?: AbortSignal): Promise<true> {
    validateCommandContext(params.scope, params.languageCode);
    await this.call<true>("deleteMyCommands", commandContextBody(params.scope, params.languageCode), { signal });
    return true;
  }

  /**
   * Reports the bot's webhook state. Empty `state` means it is still polling.
   *
   * The one method with no conformance case until 2026-09-10, because the
   * contract did not know the surface existed.
   */
  async getWebhookInfo(signal?: AbortSignal): Promise<WebhookInfo> {
    const raw = await this.call<WireWebhookInfo>("getWebhookInfo", {}, { signal });
    const info: WebhookInfo = {
      url: raw.url ?? "",
      hasSecretToken: raw.has_secret_token ?? false,
      pendingUpdateCount: raw.pending_update_count ?? 0,
    };
    if (raw.last_error_date) info.lastErrorDate = new Date(raw.last_error_date * 1000);
    if (raw.last_error_message) info.lastErrorMessage = raw.last_error_message;
    if (raw.state) info.state = raw.state as "active" | "suspended";
    if (raw.developer_key_preview) info.developerKeyPreview = raw.developer_key_preview;
    return info;
  }

  async sendChatAction(
    params: { chatId: ChatID; action: ChatAction },
    signal?: AbortSignal,
  ): Promise<true> {
    await this.call<true>("sendChatAction", { chat_id: params.chatId, action: params.action }, { signal });
    return true;
  }

  /**
   * Streams an attachment's bytes from its `url` (G14).
   *
   * The url is fetched exactly as received: it may carry a signature that
   * rebuilding it would break. It points at the media store, not at the Bot
   * API, so the request carries no token. Nothing is buffered; the caller reads
   * the stream (in Node, `Readable.fromWeb(stream)` pipes it to a file).
   */
  async download(attachment: Pick<Attachment, "url">, signal?: AbortSignal): Promise<ReadableStream<Uint8Array>> {
    const where = withoutQuery(attachment.url);
    let response: Response;
    try {
      response = await this.doFetch(attachment.url, { method: "GET", redirect: "follow", ...(signal ? { signal } : {}) });
    } catch (error) {
      // The query may hold a signature that grants access to the file: keep it
      // out of the message, like the token.
      throw new ChaskyTransportError(`download of ${where} failed: ${describe(error).replaceAll(attachment.url, where)}`, {
        cause: redactError(error, this.token),
        token: this.token,
      });
    }
    if (!response.ok) {
      await response.body?.cancel().catch(() => {});
      throw new ChaskyDownloadError(response.status, where);
    }
    return response.body ?? new ReadableStream<Uint8Array>({ start: (c) => c.close() });
  }

  private clampLimit(limit: number | undefined): number {
    if (limit === undefined) return MAX_LIMIT;
    if (!Number.isInteger(limit) || limit < 1) {
      // The server answers 400 to these. Rejecting locally, with the reason,
      // beats spending a request to be told the same thing less clearly.
      throw new ChaskyUsageError(`limit must be an integer of at least 1, got ${limit}`);
    }
    if (limit > MAX_LIMIT) {
      this.warn(`limit ${limit} clamped to the server maximum of ${MAX_LIMIT}`);
      return MAX_LIMIT;
    }
    return limit;
  }

  private clampHistoryLimit(limit: number): number {
    if (!Number.isInteger(limit) || limit < 1) {
      throw new ChaskyUsageError(`limit must be an integer of at least 1, got ${limit}`);
    }
    if (limit > MAX_HISTORY_LIMIT) {
      this.warn(`history limit ${limit} clamped to the server maximum of ${MAX_HISTORY_LIMIT}`);
      return MAX_HISTORY_LIMIT;
    }
    return limit;
  }

  private clampTimeout(seconds: number | undefined): number {
    if (seconds === undefined) return 0;
    if (!Number.isInteger(seconds) || seconds < 0) {
      throw new ChaskyUsageError(`timeoutSeconds must be a non-negative integer, got ${seconds}`);
    }
    if (seconds > MAX_TIMEOUT_SECONDS) {
      this.warn(`timeoutSeconds ${seconds} clamped to the server maximum of ${MAX_TIMEOUT_SECONDS}`);
      return MAX_TIMEOUT_SECONDS;
    }
    return seconds;
  }

  private async call<T>(
    method: string,
    body: unknown,
    options: { headers?: Record<string, string>; signal?: AbortSignal | undefined },
  ): Promise<T> {
    const url = `${this.baseUrl}/${tokenSegment(this.token)}/${method}`;
    // A stream is a prepared body (a file upload); anything else is JSON.
    const streamed = body instanceof ReadableStream;
    let response: Response;
    try {
      response = await this.doFetch(url, {
        method: "POST",
        headers: streamed ? { ...options.headers } : { "content-type": "application/json", ...options.headers },
        body: streamed ? body : JSON.stringify(body),
        // Required by Node's fetch to send a stream as the body.
        ...(streamed ? { duplex: "half" } : {}),
        ...(options.signal ? { signal: options.signal } : {}),
      } as RequestInit);
    } catch (error) {
      // The URL is in here. Redact before it can reach a log.
      throw new ChaskyTransportError(`${method} could not reach the server: ${describe(error)}`, {
        cause: redactError(error, this.token),
        token: this.token,
      });
    }

    let envelope: Envelope<T>;
    try {
      envelope = (await response.json()) as Envelope<T>;
    } catch (error) {
      throw new ChaskyTransportError(`${method} returned a body that is not JSON (HTTP ${response.status})`, {
        cause: redactError(error, this.token),
        token: this.token,
      });
    }

    if (!envelope.ok) {
      throw new ChaskyApiError(
        envelope.error_code ?? response.status,
        envelope.description ?? "UNKNOWN",
        method,
        envelope.parameters?.retry_after,
      );
    }
    return envelope.result;
  }
}

/**
 * origin_update_id is a positive integer, and 0 or undefined is "not set": the
 * field is left out. Anything else is refused here, before any request.
 */
function originUpdateId(method: string, value: number | undefined): number | undefined {
  if (value === undefined || value === 0) return undefined;
  if (!Number.isSafeInteger(value) || value < 0) {
    throw new ChaskyUsageError(`${method}: originUpdateId must be a positive integer, got ${value}`);
  }
  return value;
}

function toUser(raw: WireUser | undefined): BotUser {
  const user: BotUser = { id: raw?.id ?? "", name: raw?.name ?? "" };
  if (typeof raw?.is_bot === "boolean") user.isBot = raw.is_bot;
  if (typeof raw?.username === "string") user.username = raw.username;
  if (typeof raw?.email === "string") user.email = raw.email;
  return user;
}

function toChat(raw: WireChat): Chat {
  const chat: Chat = { id: raw.id, type: raw.type };
  if (raw.title !== undefined) chat.title = raw.title;
  if (typeof raw.surface === "string") chat.surface = raw.surface;
  return chat;
}

function toBotMessage(raw: WireBotMessage): BotMessage {
  const message: BotMessage = {
    messageId: raw.message_id,
    from: toUser(raw.from),
    chat: toChat(raw.chat),
    date: new Date((raw.date ?? 0) * 1000),
    text: raw.text ?? "",
  };
  // G12: ids pass through as the strings they arrived as.
  if (raw.mentions?.length) message.mentions = raw.mentions.map((m) => ({ userId: m.user_id, name: m.name ?? "" }));
  if (raw.mentioned) message.mentioned = true;
  if (raw.caption) message.caption = raw.caption;
  if (raw.attachments?.length) message.attachments = raw.attachments.map(toAttachment);
  if (raw.attachments_truncated) message.attachmentsTruncated = true;
  const reply = raw.reply_to_message;
  if (reply) message.replyToMessage = { messageId: reply.message_id, from: toUser(reply.from), text: reply.text ?? "" };
  const markup = fromWireKeyboard(raw.reply_markup);
  if (markup) message.replyMarkup = markup;
  if (typeof raw.inbox_id === "string") message.inboxId = raw.inbox_id;
  if (raw.is_note) message.isNote = true;
  if (raw.has_attachments) message.hasAttachments = true;
  return message;
}

function toAttachment(raw: WireAttachment): Attachment {
  const attachment: Attachment = {
    fileId: raw.file_id,
    kind: raw.kind,
    fileName: raw.file_name ?? "",
    mimeType: raw.mime_type ?? "",
    fileSize: raw.file_size ?? 0,
    url: raw.url,
  };
  if (raw.width) attachment.width = raw.width;
  if (raw.height) attachment.height = raw.height;
  if (raw.duration) attachment.duration = raw.duration;
  return attachment;
}

function toMemberState(raw: WireMemberState | undefined): ChatMemberState {
  const state: ChatMemberState = { status: raw?.status ?? "" };
  if (raw?.read_mode) state.readMode = raw.read_mode;
  if (raw?.history_mode) state.historyMode = raw.history_mode;
  return state;
}

/** G10: a kind without a field here still becomes an Update, carrying `raw`. */
export function toUpdate(raw: WireUpdate): Update {
  const update: Update = { updateId: raw.update_id, raw: raw as unknown as Record<string, unknown> };
  if (raw.message) update.message = toBotMessage(raw.message);
  const member = raw.my_chat_member;
  if (member) {
    update.myChatMember = {
      chat: toChat(member.chat),
      from: toUser(member.from),
      date: new Date((member.date ?? 0) * 1000),
      oldState: toMemberState(member.old_state),
      newState: toMemberState(member.new_state),
    };
  }
  const callback = raw.callback_query;
  if (callback) {
    const query: CallbackQuery = { id: callback.id, from: toUser(callback.from), data: callback.data ?? "" };
    if (callback.message) query.message = toBotMessage(callback.message);
    update.callbackQuery = query;
  }
  return update;
}

/** Loopback only, deliberately excluding *.local — mDNS can be a real machine. */
function isInsecure(baseUrl: string): boolean {
  let url: URL;
  try {
    url = new URL(baseUrl);
  } catch {
    return false;
  }
  if (url.protocol !== "http:") return false;
  const host = url.hostname.toLowerCase();
  return !(
    host === "localhost" ||
    host === "::1" ||
    host === "[::1]" ||
    host.endsWith(".localhost") ||
    /^127\./.test(host)
  );
}

/** A URL without its query, which may hold a signature. */
function withoutQuery(url: string): string {
  const cut = url.search(/[?#]/);
  return cut < 0 ? url : url.slice(0, cut);
}

function describe(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
