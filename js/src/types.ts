/**
 * Domain types. See §7.1 of ../../docs/00-spec.md.
 *
 * Every identifier is a `string` and the SDK never converts one (G9). The one
 * numeric exception is UpdateID — see §9 of the contract before "fixing" it.
 */

export type ChatID = string;
export type UserID = string;
export type MessageID = string;
export type UpdateID = number;

export interface BotUser {
  id: UserID;
  name: string;
  /** Sent in groups. Absent in a 1:1, where the sender is always a person. */
  isBot?: boolean;
  /**
   * The person's handle inside the organization, sent only to an organization
   * bot and only when the person has one. Absent means "has none", which is
   * not the same as `""`: both arrive exactly as sent.
   */
  username?: string;
  /**
   * The sender's address, sent only to an organization bot and only for a
   * Maildesk ticket. Absent when not said.
   */
  email?: string;
}

export interface Chat {
  id: ChatID;
  /**
   * `private` or `group` for a personal bot; an organization bot also sees
   * `thread`, `conversation` and `ticket`. Typed as a string on purpose: a
   * value this version does not know is passed through, never rejected (G10).
   */
  type: string;
  /**
   * Where the chat lives (`atria`, `inbox` or `maildesk`), sent only to an
   * organization bot. A string on purpose, like `type` (G10). Absent when not
   * said.
   */
  surface?: string;
  /** The group's name. Only groups have one. */
  title?: string;
}

/** A person the message mentions. Bots are never listed here. */
export interface Mention {
  userId: UserID;
  name: string;
}

/** The message being answered, as the server summarises it. */
export interface ReplyTo {
  messageId: MessageID;
  from: BotUser;
  /** Truncated by the server to 500 characters. */
  text: string;
}

/**
 * A file attached to a message (G14).
 *
 * `url` is the only way to the file: there is no getFile. It may expire within
 * hours, so download it when the update arrives (`client.download`) and do not
 * store it.
 */
export interface Attachment {
  /** Opaque, like every identifier (G9). */
  fileId: string;
  /**
   * `image`, `video`, `audio`, `voice` or `document` today. A string on
   * purpose: a kind this version does not know still arrives (G10).
   */
  kind: string;
  fileName: string;
  mimeType: string;
  /** Bytes. */
  fileSize: number;
  url: string;
  /** Images and videos, when the server knows them. */
  width?: number;
  height?: number;
  /** Seconds, for audio, voice and video, when the server knows it. */
  duration?: number;
}

export interface BotMessage {
  messageId: MessageID;
  from: BotUser;
  chat: Chat;
  /** The wire carries seconds; this is a Date. */
  date: Date;
  /** Empty when the message carries attachments: their text is `caption`. */
  text: string;
  /** What was written with the attachments. Absent when nothing was. */
  caption?: string;
  /** At most 10; absent when none (G14). */
  attachments?: Attachment[];
  /** True when the message had more than the 10 attachments delivered. */
  attachmentsTruncated?: boolean;
  /** The people mentioned, as the server sent them (G12). Absent when none. */
  mentions?: Mention[];
  /** True only when the message mentions THIS bot. Absent otherwise. */
  mentioned?: boolean;
  replyToMessage?: ReplyTo;
  /**
   * The keyboard the message carries. Only on the bot's own messages: a sent
   * message, its history, and the message of a callback query (G18).
   */
  replyMarkup?: InlineKeyboardMarkup;
  /** The inbox the message belongs to, sent only to an organization bot. Opaque (G9). */
  inboxId?: string;
  /** True for an internal note of an organization's inbox or ticket. Absent otherwise. */
  isNote?: boolean;
  /**
   * True when a Maildesk message has attachments the server does not list. Such
   * a message can arrive with an empty `text` and no `attachments`: it reaches
   * the text handler, not the attachment handler, because there is no file to
   * give that one. Absent otherwise.
   */
  hasAttachments?: boolean;
}

/**
 * One button of an inline keyboard. It carries exactly one of `callbackData`
 * (a tap reaches the bot as a callback query) or `url` (an https link the
 * client opens; the bot is not told).
 */
export interface InlineKeyboardButton {
  /** 1 to 64 characters after trimming spaces. */
  text: string;
  /** 1 to 64 BYTES, not characters. Two buttons may carry the same data. */
  callbackData?: string;
  /** Absolute https, with a host and no user or password, up to 2048 bytes. */
  url?: string;
}

/** Rows of buttons, top to bottom: 1 to 10 rows, 1 to 8 a row, 50 in all. */
export interface InlineKeyboardMarkup {
  inlineKeyboard: InlineKeyboardButton[][];
}

/**
 * A command the app offers in the bot's menu, when someone types `/` or taps
 * «Menu» (G19). It only helps people write it: the bot still receives a plain
 * text message, `/command` and whatever follows, and has to handle any other
 * text too.
 */
export interface BotCommand {
  /** 1 to 32 of `a-z`, `0-9` and `_`, without the slash. */
  command: string;
  /** 1 to 256 characters on one line, counted after trimming spaces. */
  description: string;
}

/** Which chats a list applies to. Reserved: only `{ type: "default" }` today. */
export interface BotCommandScope {
  type: string;
}

/** A person tapped a callback button of one of the bot's messages (G18). */
export interface CallbackQuery {
  /** Answer it with answerCallbackQuery, once, within 15 minutes. */
  id: string;
  /** Who tapped. */
  from: BotUser;
  /** The message tapped, with the keyboard it had when tapped. */
  message?: BotMessage;
  /** The tapped button's `callbackData`, exactly as the bot set it. */
  data: string;
}

/** `member` or `left`; the modes only travel while the bot is a member. */
export interface ChatMemberState {
  status: string;
  /** `all` or `mentions`. */
  readMode?: string;
  /** `full` or `since_join`. */
  historyMode?: string;
}

/** The bot was added to a group, had its modes changed, or left it. */
export interface ChatMemberUpdated {
  chat: Chat;
  /** Who made the change. */
  from: BotUser;
  date: Date;
  oldState: ChatMemberState;
  newState: ChatMemberState;
}

export interface Update {
  updateId: UpdateID;
  message?: BotMessage;
  myChatMember?: ChatMemberUpdated;
  callbackQuery?: CallbackQuery;
  /**
   * The update exactly as the server sent it. For a kind this version has no
   * field for, this is the only way to read it — and it still arrives (G10).
   */
  raw: Record<string, unknown>;
}

export interface BotIdentity {
  id: UserID;
  isBot: true;
  username: string;
  /**
   * Mapped from the server's `first_name`. That field is Telegram-shaped while
   * the rest of the contract is Chasky-shaped (`from.name`); the SDK absorbs the
   * asymmetry rather than propagating it. Server request S2 in §13.
   */
  displayName: string;
}

export type ChatAction = "typing";

/**
 * One page of `getChatHistory`, newest message first (G16).
 *
 * A page can hold fewer messages than the limit while `hasMore` is true: the
 * server can drop a message after counting the page (an attachment whose files
 * are gone). Only `hasMore` says whether older messages remain.
 */
export interface ChatHistoryPage {
  messages: BotMessage[];
  hasMore: boolean;
}

/**
 * What `getWebhookInfo` reports.
 *
 * An empty `state` means the bot has no destination registered and is still
 * polling; `active` and `suspended` are the webhook states. `hasSecretToken`
 * answers "is one configured", never "which one" — the server does not reveal
 * it and neither does this.
 */
export interface WebhookInfo {
  url: string;
  hasSecretToken: boolean;
  pendingUpdateCount: number;
  /**
   * The LAST RUN of failures, not all time: a successful delivery clears them.
   * An error from three days ago beside a working webhook explains nothing.
   */
  lastErrorDate?: Date;
  lastErrorMessage?: string;
  /** Empty means polling. */
  state?: "active" | "suspended";
  /**
   * The preview (`sk_` and six hex) of the developer key the webhook was
   * registered with: which key a rotation has to move it off. Never the key
   * and never its hash. Revoking that key suspends the webhook with
   * `WEBHOOK_KEY_REVOKED`.
   */
  developerKeyPreview?: string;
}

export interface WireWebhookInfo {
  url?: string;
  has_secret_token?: boolean;
  pending_update_count?: number;
  last_error_date?: number;
  last_error_message?: string;
  state?: string;
  developer_key_preview?: string;
}

/** The `{ok, result}` / `{ok:false, error_code, description}` envelope. */
export type Envelope<T> =
  | { ok: true; result: T }
  | { ok: false; error_code?: number; description?: string; parameters?: { retry_after?: number } };

/** Wire shapes, before mapping. Never exported from the package root. */
export interface WireUser {
  id: UserID;
  name: string;
  is_bot?: boolean;
  username?: string;
  email?: string;
}

/** What sendNote returns: the id of the note and the chat it is in. */
export interface Note {
  noteId: string;
  chat: Chat;
}

export interface WireNote {
  note_id: string;
  chat: WireChat;
}

export interface WireChat {
  id: ChatID;
  type: string;
  title?: string;
  surface?: string;
}

export interface WireAttachment {
  file_id: string;
  kind: string;
  file_name?: string;
  mime_type?: string;
  file_size?: number;
  url: string;
  width?: number;
  height?: number;
  duration?: number;
}

export interface WireBotMessage {
  message_id: MessageID;
  from?: WireUser;
  chat: WireChat;
  date: number;
  text: string;
  caption?: string;
  attachments?: WireAttachment[];
  attachments_truncated?: boolean;
  mentions?: { user_id: UserID; name?: string }[];
  mentioned?: boolean;
  reply_to_message?: { message_id: MessageID; from?: WireUser; text?: string };
  reply_markup?: WireInlineKeyboardMarkup;
  inbox_id?: string;
  is_note?: boolean;
  has_attachments?: boolean;
}

export interface WireInlineKeyboardButton {
  text: string;
  callback_data?: string;
  url?: string;
}

export interface WireInlineKeyboardMarkup {
  inline_keyboard: WireInlineKeyboardButton[][];
}

export interface WireChatHistory {
  messages?: WireBotMessage[];
  has_more?: boolean;
}

export interface WireMemberState {
  status: string;
  read_mode?: string;
  history_mode?: string;
}

export interface WireUpdate {
  update_id: UpdateID;
  message?: WireBotMessage;
  my_chat_member?: {
    chat: WireChat;
    from?: WireUser;
    date: number;
    old_state?: WireMemberState;
    new_state?: WireMemberState;
  };
  callback_query?: {
    id: string;
    from?: WireUser;
    message?: WireBotMessage;
    data?: string;
  };
}

/**
 * A list in Chasky's audio library. It belongs to the person who asked the bot
 * for it, is born private and counts against their space.
 */
export interface AudioList {
  listId: string;
  name: string;
  ownerId: UserID;
}

/** One audio of a list; `duration` is in seconds and `fileSize` in bytes. */
export interface Audio {
  trackId: string;
  listId: string;
  title: string;
  duration: number;
  mimeType: string;
  fileSize: number;
}
