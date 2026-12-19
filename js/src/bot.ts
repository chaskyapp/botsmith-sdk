import {
  ChaskyBotClient,
  type AddAudioToListParams,
  type ChaskyBotClientOptions,
  type FindChatsParams,
  type MyCommandsParams,
  type SetMyCommandsParams,
} from "./client.js";
import { ChaskyUsageError, classify, retryDelayMs } from "./errors.js";
import type { InputFile } from "./files.js";
import { polling, sleep, type Transport } from "./polling.js";
import type { Audio, AudioList, BotCommand, BotMessage, CallbackQuery, Chat, ChatHistoryPage, ChatID, InlineKeyboardMarkup, MessageID, Note, Update, UserID } from "./types.js";

export interface Context {
  readonly update: Update;
  readonly message: BotMessage;
  readonly chatId: ChatID;
  readonly client: ChaskyBotClient;
  /** sendMessage to this update's chat, with a managed Idempotency-Key. */
  reply(text: string, options?: ReplyOptions): Promise<BotMessage>;
  /**
   * sendDocument to this update's chat, with a managed Idempotency-Key. A
   * transient failure resends the whole file under the same key; a 413 is not
   * resent (G15).
   */
  replyWithDocument(document: InputFile, options?: DocumentReplyOptions): Promise<BotMessage>;
  /**
   * createAudioList for whoever wrote this update's message, with this bot
   * authorized to add to it. The same message answers the same list, so a
   * transient failure is retried.
   */
  createAudioList(name: string): Promise<AudioList>;
  /** `bot.addAudioToList` from inside a handler. */
  addAudioToList(params: AddAudioToListParams): Promise<Audio>;
  /**
   * sendNote to this update's chat (inbox or Maildesk). It is sent once: the
   * server has no Idempotency-Key for notes, so a resend after a failure that
   * may have reached it would leave the note twice. A transient failure is
   * thrown, and the author decides.
   */
  note(text: string, options?: NoteOptions): Promise<Note>;
  /** Explicit on purpose — the runtime never sends a chat action by itself. */
  typing(): Promise<void>;
  /**
   * setMessageReaction on this update's message: an emoji, a canonical key,
   * or `""` to remove. A transient failure is retried; the call is idempotent
   * (G17).
   */
  react(reaction: string): Promise<void>;
  /** This chat's history, page by page, newest first (G16). */
  history(options?: { limit?: number }): AsyncGenerator<ChatHistoryPage, void, undefined>;
}

export interface ReplyOptions {
  replyToMessageId?: MessageID;
  /** `{ "<name as it appears in text>": "<user id>" }`, as in sendMessage. */
  mentions?: Record<string, UserID>;
  /** Buttons under the reply, built with `inlineKeyboard` (G18). */
  replyMarkup?: InlineKeyboardMarkup;
  /**
   * The update this reply answers, for an organization bot. Never filled in
   * from the event: leave it out and it is not sent.
   */
  originUpdateId?: number;
  /**
   * The inbox of an `inbox:conv:` chat. Left out, the reply uses the incoming
   * message's own (see `inboxFor`).
   */
  inboxId?: string;
  /** `"es"` or `"en"`: the language of the footer the server appends to a reply to an external customer. Sent only when set. */
  lang?: string;
}

export interface NoteOptions {
  /** As in `ReplyOptions`. */
  inboxId?: string;
  /** Marks the note as a draft reply a member can send to the customer. */
  suggestedReply?: boolean;
  /** As in `ReplyOptions`. */
  originUpdateId?: number;
}

/**
 * The inbox id a shortcut sends: the caller's, else, in an `inbox:conv:` chat,
 * the one of the message being answered, which is the inbox the server
 * requires there. It is read from the message's own fields (surface, type and
 * inbox id) and never from the chat id, which stays opaque (G9). Anywhere else
 * nothing is added: the server ignores it.
 */
function inboxFor(message: BotMessage, explicit: string | undefined): string | undefined {
  if (explicit) return explicit;
  const { surface, type } = message.chat;
  return surface === "inbox" && type === "conversation" ? message.inboxId : undefined;
}

/** What a callback handler receives: a tap on one of the bot's buttons (G18). */
export interface CallbackContext {
  readonly update: Update;
  readonly callbackQuery: CallbackQuery;
  readonly client: ChaskyBotClient;
  /**
   * answerCallbackQuery for this tap. Call it once: a second answer is 400
   * CALLBACK_QUERY_ALREADY_ANSWERED, which is thrown and never retried. A
   * transient failure (a 429, a 5xx, the network) is retried. The runtime never
   * answers on its own: a tap left unanswered ends its loading state after 15
   * seconds.
   */
  answer(options?: { text?: string; showAlert?: boolean }): Promise<void>;
  /**
   * editMessageText on the tapped message. Without `replyMarkup` the keyboard
   * is removed, as in Telegram. A transient failure is retried; 400
   * MESSAGE_NOT_CHANGED is thrown and never retried. Throws a usage error when
   * the tap carried no message.
   */
  editText(text: string, options?: { replyMarkup?: InlineKeyboardMarkup }): Promise<BotMessage>;
  /**
   * editMessageReplyMarkup on the tapped message: only the buttons change.
   * Without a keyboard, it removes the one the message has. Retried and thrown
   * like `editText`.
   */
  editReplyMarkup(replyMarkup?: InlineKeyboardMarkup): Promise<BotMessage>;
}

export type CallbackHandler = (ctx: CallbackContext) => void | Promise<void>;

export interface DocumentReplyOptions extends ReplyOptions {
  /** Up to 1024 characters; mentions name people as they appear here. */
  caption?: string;
}

export type Handler = (ctx: Context) => void | Promise<void>;

/** Sees every update, including `myChatMember` and kinds this version has no field for. */
export type UpdateHandler = (update: Update, client: ChaskyBotClient) => void | Promise<void>;

export interface CreateBotOptions extends ChaskyBotClientOptions {
  transport?: Transport | undefined;
  /** Attempts for one logical send before giving up. All reuse the same key. */
  sendAttempts?: number | undefined;
}

export interface Bot {
  command(name: string, handler: Handler): Bot;
  on(event: "text", handler: Handler): Bot;
  /**
   * Runs for a message that carries attachments, instead of the text and
   * command handlers: its `text` is empty and what was written is `caption`
   * (G14).
   */
  on(event: "attachment", handler: Handler): Bot;
  /**
   * Runs for a tap on a callback button. The update carries no message, so
   * the text and command handlers never see it (G18).
   */
  on(event: "callback_query", handler: CallbackHandler): Bot;
  /** Runs before the text and command handlers, for every update (G10). */
  on(event: "update", handler: UpdateHandler): Bot;
  onError(listener: (error: unknown) => void): Bot;
  /**
   * Replaces the command menu the app shows in this bot's chats (G19). Refused
   * before any request when the server would refuse it; `[]` clears the menu.
   * A transient failure (a 429, a 5xx, the network) is retried, waiting what
   * a 429 asks for: the call replaces the whole list, so resending it is
   * always safe. Declaring the same list on every start changes nothing and
   * spends no quota. The menu does not come from `command()`: it is the list
   * declared here.
   */
  setMyCommands(commands: readonly BotCommand[], options?: Omit<SetMyCommandsParams, "commands">): Promise<void>;
  /** The menu as the server has it, in order. Retried like `setMyCommands`. */
  getMyCommands(options?: MyCommandsParams): Promise<BotCommand[]>;
  /** Clears the menu. Retried like `setMyCommands`. */
  deleteMyCommands(options?: MyCommandsParams): Promise<void>;
  /**
   * Looks a customer up by `email` or `phone` with `client.findChats`,
   * retrying the transient. It only reads, so a resend is safe; a 429
   * SMITH_FIND_CHATS_RATE_LIMITED waits its `retryAfter`.
   */
  findChats(params: FindChatsParams): Promise<Chat[]>;
  /**
   * `client.addAudioToList` with a managed Idempotency-Key: a transient
   * failure resends the whole file under the same key.
   */
  addAudioToList(params: AddAudioToListParams): Promise<Audio>;
  onFatal(listener: (error: unknown) => void): Bot;
  start(): Promise<void>;
  stop(): Promise<void>;
  readonly client: ChaskyBotClient;
}

export function createBot(options: CreateBotOptions): Bot {
  const client = new ChaskyBotClient(options);

  const transport = options.transport ?? polling();
  const sendAttempts = options.sendAttempts ?? 4;
  const commands = new Map<string, Handler>();
  const textHandlers: Handler[] = [];
  const attachmentHandlers: Handler[] = [];
  const callbackHandlers: CallbackHandler[] = [];
  const updateHandlers: UpdateHandler[] = [];
  const errorListeners: ((error: unknown) => void)[] = [];
  const fatalListeners: ((error: unknown) => void)[] = [];

  let controller: AbortController | null = null;
  let loop: Promise<void> | null = null;
  /** Learned from getMe the first time a suffixed command needs it (G13). */
  let username: string | undefined;

  const emitError = (error: unknown): void => {
    for (const listener of errorListeners) listener(error);
  };
  const emitFatal = (error: unknown): void => {
    for (const listener of fatalListeners) listener(error);
  };

  async function dispatch(update: Update): Promise<void> {
    for (const updateHandler of updateHandlers) await updateHandler(update, client);
    const callbackQuery = update.callbackQuery;
    if (callbackQuery) {
      const ctx = makeCallbackContext(update, callbackQuery);
      for (const callbackHandler of callbackHandlers) await callbackHandler(ctx);
      return;
    }
    const message = update.message;
    if (!message) return;
    const ctx = makeContext(update, message);
    if (message.attachments?.length) {
      // Never the text handler: it would see "" and answer a file as if it
      // were an empty message (G14).
      for (const attachmentHandler of attachmentHandlers) await attachmentHandler(ctx);
      return;
    }
    const handler = await commandHandler(message.text);
    if (handler) {
      await handler(ctx);
      return;
    }
    for (const textHandler of textHandlers) await textHandler(ctx);
  }

  /** The handler for a command addressed to this bot, if any (G13). */
  async function commandHandler(text: string): Promise<Handler | undefined> {
    const { name, target } = parseCommand(text);
    const handler = name ? commands.get(name) : undefined;
    if (!handler || target === undefined) return handler;
    // Asked once, and only when a suffix makes it matter. A failure is not
    // cached: it surfaces like any handler failure and the next suffixed
    // command asks again.
    username ??= (await client.getMe(controller?.signal)).username;
    return sameUsername(target, username) ? handler : undefined;
  }

  function makeContext(update: Update, message: BotMessage): Context {
    return {
      update,
      message,
      chatId: message.chat.id,
      client,
      reply: (text, replyOptions) => {
        const inbox = inboxFor(message, replyOptions?.inboxId);
        return sendWithRetry(
          // G9: the chat id goes back exactly as it arrived. Never parsed,
          // never coerced — a coerced id addresses the wrong chat silently.
          (send) =>
            client.sendMessage(
              {
                chatId: message.chat.id,
                text,
                ...(replyOptions?.replyToMessageId ? { replyToMessageId: replyOptions.replyToMessageId } : {}),
                ...(replyOptions?.mentions ? { mentions: replyOptions.mentions } : {}),
                ...(replyOptions?.replyMarkup ? { replyMarkup: replyOptions.replyMarkup } : {}),
                ...(replyOptions?.originUpdateId ? { originUpdateId: replyOptions.originUpdateId } : {}),
                ...(inbox ? { inboxId: inbox } : {}),
                ...(replyOptions?.lang ? { lang: replyOptions.lang } : {}),
              },
              send,
            ),
          { attempts: sendAttempts, signal: controller?.signal, onError: emitError },
        );
      },
      note: (text, noteOptions) => {
        const inbox = inboxFor(message, noteOptions?.inboxId);
        return client.sendNote(
          {
            chatId: message.chat.id,
            text,
            ...(inbox ? { inboxId: inbox } : {}),
            ...(noteOptions?.suggestedReply ? { suggestedReply: true } : {}),
            ...(noteOptions?.originUpdateId ? { originUpdateId: noteOptions.originUpdateId } : {}),
          },
          controller?.signal,
        );
      },
      replyWithDocument: (document, replyOptions) =>
        sendWithRetry(
          // Each attempt calls document.open() again: the retry is the whole
          // file, not what was left of the first stream.
          (send) =>
            client.sendDocument(
              {
                chatId: message.chat.id,
                document,
                ...(replyOptions?.caption ? { caption: replyOptions.caption } : {}),
                ...(replyOptions?.replyToMessageId ? { replyToMessageId: replyOptions.replyToMessageId } : {}),
                ...(replyOptions?.mentions ? { mentions: replyOptions.mentions } : {}),
                ...(replyOptions?.replyMarkup ? { replyMarkup: replyOptions.replyMarkup } : {}),
                ...(replyOptions?.originUpdateId ? { originUpdateId: replyOptions.originUpdateId } : {}),
              },
              send,
            ),
          { attempts: sendAttempts, signal: controller?.signal, onError: emitError },
        ),
      createAudioList: (name) =>
        withRetry((signal) => client.createAudioList({ messageId: message.messageId, name }, signal), {
          attempts: sendAttempts,
          signal: controller?.signal,
          onError: emitError,
        }),
      addAudioToList: (params) => addAudio(params),
      typing: async () => {
        await client.sendChatAction({ chatId: message.chat.id, action: "typing" }, controller?.signal);
      },
      react: async (reaction) => {
        await withRetry(
          (signal) =>
            client.setMessageReaction({ chatId: message.chat.id, messageId: message.messageId, reaction }, signal),
          { attempts: sendAttempts, signal: controller?.signal, onError: emitError },
        );
      },
      history: (historyOptions) =>
        client.chatHistoryPages(
          { chatId: message.chat.id, ...(historyOptions?.limit !== undefined ? { limit: historyOptions.limit } : {}) },
          controller?.signal,
        ),
    };
  }

  function addAudio(params: AddAudioToListParams): Promise<Audio> {
    return sendWithRetry((send) => client.addAudioToList(params, send), {
      attempts: sendAttempts,
      signal: controller?.signal,
      onError: emitError,
    });
  }

  function makeCallbackContext(update: Update, callbackQuery: CallbackQuery): CallbackContext {
    return {
      update,
      callbackQuery,
      client,
      answer: async (answerOptions) => {
        await withRetry(
          (signal) =>
            client.answerCallbackQuery(
              {
                callbackQueryId: callbackQuery.id,
                ...(answerOptions?.text ? { text: answerOptions.text } : {}),
                ...(answerOptions?.showAlert ? { showAlert: true } : {}),
              },
              signal,
            ),
          { attempts: sendAttempts, signal: controller?.signal, onError: emitError },
        );
      },
      editText: (text, editOptions) => {
        const message = tappedMessage(callbackQuery, "editText");
        return withRetry(
          (signal) =>
            client.editMessageText(
              {
                chatId: message.chat.id,
                messageId: message.messageId,
                text,
                ...(editOptions?.replyMarkup ? { replyMarkup: editOptions.replyMarkup } : {}),
              },
              signal,
            ),
          { attempts: sendAttempts, signal: controller?.signal, onError: emitError },
        );
      },
      editReplyMarkup: (replyMarkup) => {
        const message = tappedMessage(callbackQuery, "editReplyMarkup");
        return withRetry(
          (signal) =>
            client.editMessageReplyMarkup(
              { chatId: message.chat.id, messageId: message.messageId, ...(replyMarkup ? { replyMarkup } : {}) },
              signal,
            ),
          { attempts: sendAttempts, signal: controller?.signal, onError: emitError },
        );
      },
    };
  }

  const bot: Bot = {
    client,
    command(name, handler) {
      commands.set(name.replace(/^\//, ""), handler);
      return bot;
    },
    on(event: "text" | "attachment" | "callback_query" | "update", handler: Handler | CallbackHandler | UpdateHandler) {
      if (event === "update") updateHandlers.push(handler as UpdateHandler);
      else if (event === "callback_query") callbackHandlers.push(handler as CallbackHandler);
      else if (event === "attachment") attachmentHandlers.push(handler as Handler);
      else textHandlers.push(handler as Handler);
      return bot;
    },
    onError(listener) {
      errorListeners.push(listener);
      return bot;
    },
    addAudioToList: addAudio,
    findChats(params) {
      return withRetry((signal) => client.findChats(params, signal), {
        attempts: sendAttempts,
        signal: controller?.signal,
        onError: emitError,
      });
    },
    async setMyCommands(commandList, commandOptions) {
      await withRetry((signal) => client.setMyCommands({ ...commandOptions, commands: commandList }, signal), {
        attempts: sendAttempts,
        signal: controller?.signal,
        onError: emitError,
      });
    },
    getMyCommands(commandOptions) {
      return withRetry((signal) => client.getMyCommands(commandOptions, signal), {
        attempts: sendAttempts,
        signal: controller?.signal,
        onError: emitError,
      });
    },
    async deleteMyCommands(commandOptions) {
      await withRetry((signal) => client.deleteMyCommands(commandOptions, signal), {
        attempts: sendAttempts,
        signal: controller?.signal,
        onError: emitError,
      });
    },
    onFatal(listener) {
      fatalListeners.push(listener);
      return bot;
    },
    async start() {
      // G1: one in-flight poll per instance. Two overlapping polls on one bot
      // used to split the updates silently; the server now answers 409, but the
      // SDK should never be the one causing it.
      if (controller) throw new ChaskyUsageError("this bot is already started; call stop() before starting again");
      controller = new AbortController();
      const signal = controller.signal;
      loop = transport
        .run({ client, onUpdate: dispatch, onError: emitError, onFatal: emitFatal, signal })
        .catch((error: unknown) => {
          // A transport that throws out of its own loop is a bug in the SDK, not
          // in the author's bot. It must still reach them rather than vanish
          // into an unhandled rejection.
          emitFatal(error);
        });
    },
    async stop() {
      // G8: abort the in-flight long poll instead of waiting out the server's
      // deadline, which can be 30 seconds away.
      controller?.abort();
      controller = null;
      await loop?.catch(() => {});
      loop = null;
    },
  };

  return bot;
}

/**
 * G4: one key per logical message, the SAME key on every retry of THAT message.
 *
 * The key is generated once, outside the retry loop. Generating a fresh key per
 * attempt would turn a retry into a second message — the user sees the bot
 * answer twice — and reusing one key across different messages makes the server
 * discard the second SILENTLY, which is worse because it looks like it worked.
 */
async function sendWithRetry<T>(
  send: (options: { idempotencyKey: string; signal?: AbortSignal }) => Promise<T>,
  options: RetryOptions,
): Promise<T> {
  const idempotencyKey = newIdempotencyKey();
  return withRetry((signal) => send({ idempotencyKey, ...(signal ? { signal } : {}) }), options);
}

interface RetryOptions {
  attempts: number;
  signal?: AbortSignal | undefined;
  onError: (error: unknown) => void;
}

/** Retries the transient (G7, G11); anything else is thrown at once. */
async function withRetry<T>(call: (signal: AbortSignal | undefined) => Promise<T>, options: RetryOptions): Promise<T> {
  let lastError: unknown;
  for (let attempt = 1; attempt <= options.attempts; attempt++) {
    if (options.signal?.aborted) break;
    try {
      return await call(options.signal);
    } catch (error) {
      lastError = error;
      if (classify(error, "call") !== "transient") throw error;
      if (attempt === options.attempts) break;
      options.onError(error);
      // A 429 says how long to wait (G11); the key above stays the same.
      const backoff = Math.round(250 * 2 ** (attempt - 1) * (0.5 + Math.random() * 0.5));
      await sleep(retryDelayMs(error, backoff), options.signal);
    }
  }
  throw lastError;
}

/** The message a tap was on, which the edit shortcuts change. */
function tappedMessage(callbackQuery: CallbackQuery, shortcut: string): BotMessage {
  if (!callbackQuery.message) {
    throw new ChaskyUsageError(`${shortcut}: the tap carried no message to edit; use the client with its chat and message ids`);
  }
  return callbackQuery.message;
}

function newIdempotencyKey(): string {
  const uuid = globalThis.crypto?.randomUUID?.();
  if (!uuid) {
    // Without randomness a unique key cannot be produced, and reusing one makes
    // the server drop the message without saying so. Not sending is the safer
    // failure: it is visible.
    throw new ChaskyUsageError("no secure randomness available to build an Idempotency-Key; refusing to send");
  }
  return uuid;
}

/**
 * Splits `/name@target args` into its name and target, by the server's rule
 * (isCommandFor): the command word runs from the slash to the first whitespace,
 * with no trimming before the slash. `target` is undefined when there is no
 * `@`, and `""` for a bare `/name@`, which addresses no bot. An empty `name`
 * means the text is not a command at all.
 */
function parseCommand(text: string): { name: string; target: string | undefined } {
  const match = /^\/([^ \t\r\n]*)/.exec(text);
  if (!match) return { name: "", target: undefined };
  const word = match[1]!;
  const at = word.indexOf("@");
  return at < 0 ? { name: word, target: undefined } : { name: word.slice(0, at), target: word.slice(at + 1) };
}

/** Case-insensitive, with a leading `@` ignored on the bot's side. */
function sameUsername(target: string, username: string): boolean {
  return target !== "" && target.toLowerCase() === username.replace(/^@/, "").toLowerCase();
}
