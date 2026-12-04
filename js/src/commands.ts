import { ChaskyUsageError } from "./errors.js";
import type { BotCommand, BotCommandScope } from "./types.js";

/** The server's limits for the command menu (G19). */
export const MAX_BOT_COMMANDS = 100;
export const MAX_COMMAND_NAME_LENGTH = 32;
export const MAX_COMMAND_DESCRIPTION_CHARACTERS = 256;
/** Bytes of every name and trimmed description of the list, added up. */
export const MAX_COMMANDS_BYTES = 32 * 1024;

const COMMAND_NAME = /^[a-z0-9_]{1,32}$/;

/**
 * Refuses, before any request, a list the server would answer 400 to, in the
 * server's own order and with its code: COMMANDS_INVALID for the shape (more
 * than 100, a description that is empty after trimming spaces, over 256
 * characters or with a control character, or over 32 KB in all),
 * COMMAND_NAME_INVALID for a name outside `^[a-z0-9_]{1,32}$`, and
 * COMMAND_DUPLICATED for a name used twice. Only the first problem is named,
 * as the server does.
 *
 * The name is never normalised: `/menu` and `Menu` are refused, not fixed, so
 * the author knows exactly what the server stores.
 */
export function validateCommands(commands: readonly BotCommand[]): void {
  if (!Array.isArray(commands)) invalid("COMMANDS_INVALID", "commands is a list; pass [] to clear the menu");
  if (commands.length > MAX_BOT_COMMANDS) {
    invalid("COMMANDS_INVALID", `a menu has at most ${MAX_BOT_COMMANDS} commands, got ${commands.length}`);
  }
  const encoder = new TextEncoder();
  let bytes = 0;
  for (const { command, description } of commands) {
    if (typeof command !== "string" || typeof description !== "string") {
      invalid("COMMANDS_INVALID", "each command has a command and a description, both strings");
    }
    // Checked before trimming: a line break at the edge is still the author's
    // mistake, and the server refuses it too.
    if (/[\u0000-\u001f\u007f]/.test(description)) {
      invalid("COMMANDS_INVALID", `the description of ${JSON.stringify(command)} has a line break or a control character`);
    }
    // The server trims Unicode spaces and counts code points, not UTF-16 units.
    const trimmed = description.trim();
    const length = Array.from(trimmed).length;
    if (length < 1 || length > MAX_COMMAND_DESCRIPTION_CHARACTERS) {
      invalid(
        "COMMANDS_INVALID",
        `the description of ${JSON.stringify(command)} has ${length} characters; it needs 1 to ${MAX_COMMAND_DESCRIPTION_CHARACTERS}`,
      );
    }
    bytes += encoder.encode(command).length + encoder.encode(trimmed).length;
  }
  if (bytes > MAX_COMMANDS_BYTES) {
    invalid("COMMANDS_INVALID", `the list is ${bytes} bytes; the limit is ${MAX_COMMANDS_BYTES}`);
  }
  for (const { command } of commands) {
    if (!COMMAND_NAME.test(command)) {
      invalid("COMMAND_NAME_INVALID", `${JSON.stringify(command)} must match ^[a-z0-9_]{1,32}$, without the slash`);
    }
  }
  const seen = new Set<string>();
  for (const { command } of commands) {
    if (seen.has(command)) invalid("COMMAND_DUPLICATED", `${JSON.stringify(command)} appears more than once`);
    seen.add(command);
  }
}

/**
 * `scope` and `languageCode` are reserved: only the default is accepted
 * today. Anything else is refused rather than dropped, so the author never
 * believes they declared a per-chat or per-language list when they replaced
 * the general one.
 */
export function validateCommandContext(scope: BotCommandScope | undefined, languageCode: string | undefined): void {
  if (scope !== undefined && scope.type !== "default") {
    invalid("SCOPE_NOT_SUPPORTED", `only the scope {"type": "default"} is supported, got ${JSON.stringify(scope.type)}`);
  }
  if (languageCode) invalid("LANGUAGE_CODE_NOT_SUPPORTED", `only the default language is supported, got ${JSON.stringify(languageCode)}`);
}

/** The fields the three methods share, only when set: a null is refused (M1). */
export function commandContextBody(scope: BotCommandScope | undefined, languageCode: string | undefined): Record<string, unknown> {
  const body: Record<string, unknown> = {};
  if (scope !== undefined) body["scope"] = { type: scope.type };
  if (languageCode) body["language_code"] = languageCode;
  return body;
}

function invalid(code: string, why: string): never {
  throw new ChaskyUsageError(`${code}: ${why}`);
}
