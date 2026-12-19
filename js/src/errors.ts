import { redactText } from "./redact.js";

/** An error the server described in its envelope. */
export class ChaskyApiError extends Error {
  readonly code: number;
  /** Stable, human-readable, for logs. NEVER flow control — that is `code`. */
  readonly description: string;
  readonly method: string;
  /** Seconds the server asked to wait. Only on a 429 (G11). */
  readonly retryAfter: number | undefined;

  constructor(code: number, description: string, method: string, retryAfter?: number) {
    super(`${method} failed: ${code} ${description}`);
    this.name = "ChaskyApiError";
    this.code = code;
    this.description = description;
    this.method = method;
    this.retryAfter = typeof retryAfter === "number" && retryAfter > 0 ? retryAfter : undefined;
  }
}

/**
 * Descriptions the server publishes for groups and rate limits, so a bot can
 * tell them apart in its own handling without typing the strings. The SDK
 * itself never branches on a description; flow control is `code` (§10.1), with
 * one exception: a 403 `SmithsDisabled` from the poll.
 */
export const ErrorDescription = {
  /** 403: a group where this bot is not an active member (it was removed). */
  BotNotAMember: "BOT_NOT_A_MEMBER",
  /** 400: a mention that is not an active person of the chat, or is a bot. */
  MentionNotAMember: "MENTION_NOT_A_MEMBER",
  /** 400: more than 20 mentions in one message. */
  TooManyMentions: "TOO_MANY_MENTIONS",
  /** 429: wait `retryAfter` seconds. The runtime already does (G11). */
  TooManyRequests: "TOO_MANY_REQUESTS",
  /**
   * 404 from getChatHistory or setMessageReaction: the message does not exist,
   * was deleted, belongs to another chat, or predates the bot in a group whose
   * history mode is `since_join`.
   */
  MessageNotFound: "MESSAGE_NOT_FOUND",
  /**
   * 400 from setMessageReaction: the reaction is not a canonical code-point
   * key. The SDK converts emoji itself and refuses a malformed key before
   * sending, with a ChaskyUsageError naming this code (G17).
   */
  InvalidCodePoint: "INVALID_CODE_POINT",
  /**
   * 400 from sendMessage or sendDocument: the keyboard's shape is outside the
   * server's limits. The SDK refuses it before sending, naming this code (G18).
   */
  ReplyMarkupInvalid: "REPLY_MARKUP_INVALID",
  /** 400: a button's callback data is over 64 bytes. Refused locally too (G18). */
  CallbackDataTooLong: "CALLBACK_DATA_TOO_LONG",
  /** 400: a button's url is not absolute https with a host. Refused locally too (G18). */
  ButtonUrlInvalid: "BUTTON_URL_INVALID",
  /** 400 from answerCallbackQuery: unknown, another bot's, or older than 15 minutes. */
  CallbackQueryNotFound: "CALLBACK_QUERY_NOT_FOUND",
  /** 400 from answerCallbackQuery: the tap was already answered. Never retried (G18). */
  CallbackQueryAlreadyAnswered: "CALLBACK_QUERY_ALREADY_ANSWERED",
  /**
   * 400 from editMessageText or editMessageReplyMarkup: the text and the
   * keyboard are the ones the message already has. Never retried (G18).
   */
  MessageNotChanged: "MESSAGE_NOT_CHANGED",
  /** 400 from editMessageText: the message has attachments. Never retried (G18). */
  MessageCantBeEdited: "MESSAGE_CANT_BE_EDITED",
  /**
   * 400 from setMyCommands: the list's shape, a description or its size is
   * outside the server's limits. Refused locally too, never retried (G19).
   */
  CommandsInvalid: "COMMANDS_INVALID",
  /** 400 from setMyCommands: a name outside `^[a-z0-9_]{1,32}$`. Refused locally too (G19). */
  CommandNameInvalid: "COMMAND_NAME_INVALID",
  /** 400 from setMyCommands: a name used twice. Refused locally too (G19). */
  CommandDuplicated: "COMMAND_DUPLICATED",
  /** 400 from the three command methods: a scope other than default. Refused locally too (G19). */
  ScopeNotSupported: "SCOPE_NOT_SUPPORTED",
  /** 400 from the three command methods: a language_code other than empty. Refused locally too (G19). */
  LanguageCodeNotSupported: "LANGUAGE_CODE_NOT_SUPPORTED",
  /**
   * 403 from sendMessage or sendDocument: a mention of a bot, or a reply to a
   * bot's message, that the group does not allow. Bot-to-bot is off, the pair
   * "listener hears this bot" is missing, or the listener's owner has not
   * consented (`acceptBotMessages`). A business error: not retried.
   */
  BotToBotNotAllowed: "BOT_TO_BOT_NOT_ALLOWED",
  /**
   * 403 from sendMessage or sendDocument: the group already carried 5
   * bot-to-bot messages since a person last wrote. No `retryAfter`: waiting
   * does not lift it, a person writing does. Never retried, the bot lives on (G20).
   */
  BotToBotPaused: "BOT_TO_BOT_PAUSED",
  /**
   * 503 from sendMessage or sendDocument: the server could not read the
   * group's bot-to-bot counter and refused rather than risk a loop. Nothing
   * was written; retried with the same Idempotency-Key like any 5xx (G20).
   */
  BotToBotUnavailable: "BOT_TO_BOT_UNAVAILABLE",
  /**
   * 400: the chat id is not an organization bot's `<surface>:<type>:<id>`. A
   * raw id and the old `botdm:` form are both refused. Take the id from an
   * update and send it back as it came.
   */
  ChatIdInvalid: "CHAT_ID_INVALID",
  /** 400: the method is not supported on the surface the chat belongs to. */
  MethodNotSupportedOnSurface: "METHOD_NOT_SUPPORTED_ON_SURFACE",
  /** 400: the method is not supported for organization bots. */
  MethodNotSupportedForSmith: "METHOD_NOT_SUPPORTED_FOR_SMITH",
  /** 403: the bot has not been granted the capability the call needs. */
  SmithCapabilityNotGranted: "SMITH_CAPABILITY_NOT_GRANTED",
  /**
   * 403: the bot wrote five messages in a row in a chat where no member wrote.
   * A member writing releases it, and so do 24 hours. No `retryAfter`; never
   * retried, and the bot lives on.
   */
  SmithLoopPaused: "SMITH_LOOP_PAUSED",
  /**
   * 403: organization bots are disabled. From the poll it is a pause, not a
   * stop: the runtime keeps polling every `pausedRetryMs` and reports it once
   * (§10.2). From a single call it is a business error.
   */
  SmithsDisabled: "SMITHS_DISABLED",
  /** 403: organization bots are not available. */
  SmithsNotAvailable: "SMITHS_NOT_AVAILABLE",
  /** 403: external organization bots are disabled. */
  SmithsExternalDisabled: "SMITHS_EXTERNAL_DISABLED",
  /** 400: the bot is archived. */
  SmithArchived: "SMITH_ARCHIVED",
  /**
   * 400: the chat is an `inbox:conv:` one and the call carried no inbox id.
   * `ctx.reply` and `ctx.note` fill it in from the message; the client does not.
   */
  InboxIdRequired: "INBOX_ID_REQUIRED",
  /**
   * 429: more than 30 `findChats` searches a minute for one bot. It carries
   * `retryAfter`, which `bot.findChats` waits.
   */
  SmithFindChatsRateLimited: "SMITH_FIND_CHATS_RATE_LIMITED",
  /**
   * 409: a Maildesk reply repeated an Idempotency-Key with another text. A
   * business error, never retried; the SDK makes a new key for every logical
   * message.
   */
  MaildeskReplyIdempotencyConflict: "MAILDESK_REPLY_IDEMPOTENCY_CONFLICT",
} as const;

/** The request never produced an envelope: network, DNS, abort, bad JSON. */
export class ChaskyTransportError extends Error {
  override readonly cause: unknown;

  constructor(message: string, options: { cause: unknown; token: string }) {
    super(redactText(message, options.token));
    this.name = "ChaskyTransportError";
    this.cause = options.cause;
  }
}

/**
 * Downloading an attachment answered something other than 2xx. Not an API
 * error: the media store has no envelope. A 403 or 404 usually means the url
 * expired; it cannot be renewed, there is no getFile (G14).
 */
export class ChaskyDownloadError extends Error {
  readonly status: number;

  constructor(status: number, where: string) {
    super(`download of ${where} failed: HTTP ${status}`);
    this.name = "ChaskyDownloadError";
    this.status = status;
  }
}

/** Raised locally, before spending a request. */
export class ChaskyUsageError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "ChaskyUsageError";
  }
}

/**
 * `paused` is a `403 SMITHS_DISABLED` from the poll: an administrator turned
 * BotSmith off for the organization. The bot keeps polling, slowly (§10.2).
 */
export type ErrorClass = "terminal" | "business" | "transient" | "paused";

/**
 * How long to wait before retrying: the backoff, or what the server asked
 * for in a 429 if that is longer. Waiting less only earns another 429.
 */
export function retryDelayMs(error: unknown, backoffMs: number): number {
  const seconds = error instanceof ChaskyApiError ? error.retryAfter : undefined;
  return seconds === undefined ? backoffMs : Math.max(backoffMs, seconds * 1000);
}

/**
 * Maps an error to what the SDK does with it (§10.2, G7).
 *
 * NOTE — a contract wrinkle resolved here. §10.2 classifies `403 BOT_SUSPENDED`
 * as terminal and `403 CHAT_FORBIDDEN` as business, which would require reading
 * `description`; but §10.1 forbids using `description` for flow control, and it
 * is right to, since the server does not declare it enumerated.
 *
 * The METHOD resolves it without touching the string. A 403 while polling means
 * the bot itself is barred — terminal. A 403 from a send means that one chat is
 * not ours — business, and the bot lives on. Same for 401 and 409: fatal to the
 * poller, reportable to a single call.
 *
 * The ONE exception reads the description (§10.1): a 403 from the poll whose
 * description is `SMITHS_DISABLED` is `paused`. The server declares it a pause,
 * and stopping on it would leave the bot dead with nothing to restart it.
 */
export function classify(error: unknown, source: "poll" | "call"): ErrorClass {
  if (error instanceof ChaskyApiError) {
    // A 429 is "not yet", from any source: never terminal, never dropped (G11).
    if (error.code >= 500 || error.code === 429) return "transient";
    if (source === "poll" && error.code === 403 && error.description === ErrorDescription.SmithsDisabled) {
      return "paused";
    }
    if (source === "poll" && (error.code === 401 || error.code === 403 || error.code === 409)) {
      return "terminal";
    }
    if (source === "call" && error.code === 401) return "terminal";
    return "business";
  }
  if (error instanceof ChaskyUsageError) return "business";
  return "transient";
}
