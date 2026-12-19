// Mirrors ../../conformance/SCHEMA.md. If the two disagree, SCHEMA.md wins:
// the cases are shared across three languages and this file is one reader.

export type Json = null | boolean | number | string | Json[] | { [k: string]: Json };

export interface ExpectedRequest {
  method?: string;
  /** Path only, without a query string. */
  path?: string;
  /** Partial match on the query string; values compare as strings. */
  query?: Record<string, Json>;
  body?: Record<string, Json>;
  headers?: Record<string, string>;
  /**
   * This request must arrive at least this many milliseconds after the
   * previous one did. How a case says "you were told to wait" (G11).
   */
  waitedAtLeastMs?: number;
}

export interface CannedResponse {
  status?: number;
  body?: Json;
  /** The fake fails the connection instead of answering. May contain {url}. */
  transportError?: string;
  delayMs?: number;
  /** Sent verbatim as application/octet-stream instead of a JSON body (G14). */
  rawBody?: string;
}

export interface Exchange {
  expect: ExpectedRequest;
  respond: CannedResponse;
  /**
   * Only valid on the LAST exchange. Marks it as the idle steady state: a bot
   * that is still alive keeps long-polling forever, and those polls are correct
   * behaviour, not surplus. Terminal cases (401, 409) deliberately omit it, so
   * exhaustiveness still catches a bot that should have stopped.
   */
  repeat?: boolean;
}

export interface HandlerSpec {
  kind: "reply" | "noop";
  throwOnUpdateIds?: number[];
  replyText?: string;
  /** The reply mentions everyone the update mentioned, as `{name: user_id}` (G12). */
  mentionBack?: boolean;
  /** `{ "<name>": "<reply text>" }`: each name is a command that replies with that text (G13). */
  commands?: Record<string, string>;
  /** Register an attachment handler that records what it received (G14). */
  recordAttachments?: boolean;
  /** That handler also downloads every attachment and records the byte count. */
  downloadAttachments?: boolean;
  /** Reply with a document of this many bytes instead of a text (G15). */
  replyDocument?: { fileName: string; bytes: number; caption?: string };
  /** Create an audio list for the message and add a file of this size to it (G21). */
  audioList?: { name: string; title: string; durationSeconds: number; fileName: string; bytes: number };
  /** Read the chat's whole history with the SDK's page iterator, pages of `limit` (G16). */
  readHistory?: { limit: number };
  /** React to the message with this string, through the SDK's reaction method (G17). */
  react?: string;
  /** The text reply carries this keyboard, in wire names, built with the SDK's helpers (G18). */
  replyKeyboard?: { text: string; callback_data?: string; url?: string }[][];
  /** The reply, text or document, carries this update id as originUpdateId. */
  originUpdateId?: number;
  /** The text reply carries this inbox id and footer language through the SDK's reply options. */
  replyInboxId?: string;
  replyLang?: string;
  /**
   * On each text, these organization-bot calls in order; their results go to
   * `callsSeen`. Each failure is reported and the next call still runs.
   */
  calls?: BotCall[];
  /** The text handler records each message it receives, in wire names, for `messagesSeen` (G10). */
  recordMessages?: boolean;
  /** Register a callback handler that records what it received, for `callbacksSeen` (G18). */
  recordCallbacks?: boolean;
  /** Register a callback handler that answers every tap once with this (G18). */
  answerCallback?: { text?: string; showAlert?: boolean };
  /**
   * Register a callback handler that edits the tapped message once per tap (G18):
   * the text and keyboard with `text`, only the keyboard without it. No
   * `keyboard` removes it.
   */
  editCallback?: { text?: string; keyboard?: { text: string; callback_data?: string; url?: string }[][] };
  /**
   * On each text, these calls in order, through the bot's command-menu
   * methods (G19). Each failure is reported and the next call still runs.
   */
  myCommands?: MyCommandsCall[];
}

/**
 * One organization-bot call, with its arguments in wire names. `sendNote` goes
 * through the client, to `chat_id` or else the update's chat; `note` through the
 * event shortcut; `findChats` through the bot's retrying method.
 */
export interface BotCall {
  method: "sendNote" | "note" | "findChats";
  chat_id?: string;
  text?: string;
  inbox_id?: string;
  origin_update_id?: number;
  suggested_reply?: boolean;
  email?: string;
  phone?: string;
}

/** One call to the command menu, with its arguments in wire names (G19). */
export interface MyCommandsCall {
  method: "setMyCommands" | "getMyCommands" | "deleteMyCommands";
  commands?: { command: string; description: string }[];
  scope?: { type: string };
  language_code?: string;
}

export interface ManagementCall {
  method: "capability" | "bots" | "bot" | "dialogue" | "command" | "grant" | "createBot";
  args?: Record<string, Json>;
}

export interface Assertions {
  /** Management: the id of the bot a facade call reports having created. */
  createdBotId?: string;
  /** Management: each VALUE must appear in what the calls returned. */
  resultContains?: string[];
  /** Management: the revealed token must come back from the call itself. */
  secretReturnedOnce?: string;
  /** Management: and appear in none of these places. */
  secretNotIn?: ("errors" | "warnings" | "repr")[];
  botStopped?: boolean;
  handlerRuns?: { updateId: number; times: number }[];
  errorsReported?: {
    code?: number;
    /** Management's codes are strings, not numbers. */
    managementCode?: string;
    retryable?: boolean;
    accessLost?: boolean;
    /** The message contains this; how a case names a local error (G15). */
    contains?: string;
    notContains?: string;
  }[];
  /** Exactly this many errors were reported, no more (G7). */
  errorsReportedCount?: number;
  warnings?: { contains: string }[];
  /** The second start() failed locally, without a request (G1). */
  secondStartRejected?: boolean;
  /** stop() returned within this many milliseconds (G8). */
  stoppedWithinMs?: number;
  /** Every run of the attachment handler, in order, compared exactly (G14). */
  attachmentsSeen?: Json[];
  /** Every history read, in order, compared exactly (G16). */
  historySeen?: { updateId: number; messageIds: string[] }[];
  /** Every message the text handler received, in order, compared exactly (G10). */
  messagesSeen?: Json[];
  /** Every run of the callback handler, in order, compared exactly (G18). */
  callbacksSeen?: Json[];
  /** The result of every call that succeeded, in order, compared exactly. */
  callsSeen?: Json[];
  /** Every list getMyCommands returned, in order, in wire names, compared exactly (G19). */
  commandsSeen?: Json[];
}

export interface ConformanceCase {
  id: string;
  contractVersion: string;
  guarantee: string;
  title: string;
  why: string;
  /** Absent means "runtime". */
  kind?: "runtime" | "management";
  calls?: ManagementCall[];
  bot?: {
    transport: "polling";
    options?: { limit?: number; timeoutSeconds?: number };
    handler: HandlerSpec;
    /**
     * The credential the case runs with; absent means the personal test token.
     * `{token}` in a path or a notContains stands for it.
     */
    token?: string;
    /** Call start() a second time after the first succeeds (G1). */
    startTwice?: boolean;
  };
  exchanges: Exchange[];
  assert?: Assertions;
  run?: {
    timeoutMs?: number;
    /** Wait this long, then stop() and measure. Replaces the normal wait (G8). */
    stopAfterMs?: number;
  };
}

/** A request as the fake actually saw it. */
export interface ObservedRequest {
  method: string;
  path: string;
  headers: Record<string, string>;
  body: Json;
  /** When the fake received it, in milliseconds since the epoch. */
  receivedAt: number;
}

export interface Failure {
  where: string;
  detail: string;
}
