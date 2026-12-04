package chaskybot

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// The server's limits for the command menu (G19).
const (
	MaxBotCommands             = 100
	MaxCommandNameLength       = 32
	MaxCommandDescriptionRunes = 256
	// MaxCommandsBytes is the bytes of every name and trimmed description of
	// the list, added up.
	MaxCommandsBytes = 32 * 1024
)

// Codes the server answers to a menu it refuses. The SDK refuses the same
// menus first, with a *UsageError whose message starts with the code.
const (
	// DescCommandsInvalid is a 400 from SetMyCommands: the list's shape, a
	// description or its size is outside the server's limits.
	DescCommandsInvalid = "COMMANDS_INVALID"
	// DescCommandNameInvalid is a 400 from SetMyCommands: a name outside
	// ^[a-z0-9_]{1,32}$.
	DescCommandNameInvalid = "COMMAND_NAME_INVALID"
	// DescCommandDuplicated is a 400 from SetMyCommands: a name used twice.
	DescCommandDuplicated = "COMMAND_DUPLICATED"
	// DescScopeNotSupported is a 400 from the three command methods: a scope
	// other than default.
	DescScopeNotSupported = "SCOPE_NOT_SUPPORTED"
	// DescLanguageCodeNotSupported is a 400 from the three command methods: a
	// language_code other than empty.
	DescLanguageCodeNotSupported = "LANGUAGE_CODE_NOT_SUPPORTED"
)

var commandName = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// validateCommands refuses, before any request, a list the server would answer
// 400 to, in the server's own order and with its code: COMMANDS_INVALID for the
// shape (more than 100, a description that is empty after trimming spaces,
// over 256 characters or with a control character, or over 32 KB in all),
// COMMAND_NAME_INVALID for a name outside ^[a-z0-9_]{1,32}$, and
// COMMAND_DUPLICATED for a name used twice. Only the first problem is named,
// as the server does.
//
// The name is never normalised: "/menu" and "Menu" are refused, not fixed, so
// the author knows exactly what the server stores.
func validateCommands(commands []BotCommand) error {
	if len(commands) > MaxBotCommands {
		return invalidCommands(DescCommandsInvalid, fmt.Sprintf("a menu has at most %d commands, got %d", MaxBotCommands, len(commands)))
	}
	bytes := 0
	for _, c := range commands {
		// Checked before trimming: a line break at the edge is still the
		// author's mistake, and the server refuses it too.
		for _, r := range c.Description {
			if r <= 0x1f || r == 0x7f {
				return invalidCommands(DescCommandsInvalid, fmt.Sprintf("the description of %q has a line break or a control character", c.Command))
			}
		}
		// The server trims Unicode spaces and counts code points.
		trimmed := strings.TrimSpace(c.Description)
		if n := utf8.RuneCountInString(trimmed); n < 1 || n > MaxCommandDescriptionRunes {
			return invalidCommands(DescCommandsInvalid, fmt.Sprintf("the description of %q has %d characters; it needs 1 to %d", c.Command, n, MaxCommandDescriptionRunes))
		}
		bytes += len(c.Command) + len(trimmed)
	}
	if bytes > MaxCommandsBytes {
		return invalidCommands(DescCommandsInvalid, fmt.Sprintf("the list is %d bytes; the limit is %d", bytes, MaxCommandsBytes))
	}
	for _, c := range commands {
		if !commandName.MatchString(c.Command) {
			return invalidCommands(DescCommandNameInvalid, fmt.Sprintf("%q must match ^[a-z0-9_]{1,32}$, without the slash", c.Command))
		}
	}
	seen := make(map[string]struct{}, len(commands))
	for _, c := range commands {
		if _, dup := seen[c.Command]; dup {
			return invalidCommands(DescCommandDuplicated, fmt.Sprintf("%q appears more than once", c.Command))
		}
		seen[c.Command] = struct{}{}
	}
	return nil
}

// validateCommandContext: Scope and LanguageCode are reserved, only the
// default is accepted today. Anything else is refused rather than dropped, so
// the author never believes they declared a per-chat or per-language list when
// they replaced the general one.
func validateCommandContext(scope *BotCommandScope, languageCode string) error {
	if scope != nil && scope.Type != "default" {
		return invalidCommands(DescScopeNotSupported, fmt.Sprintf(`only the scope {"type": "default"} is supported, got %q`, scope.Type))
	}
	if languageCode != "" {
		return invalidCommands(DescLanguageCodeNotSupported, fmt.Sprintf("only the default language is supported, got %q", languageCode))
	}
	return nil
}

// commandContextBody holds the fields the three methods share, only when set:
// a null is refused (M1).
func commandContextBody(scope *BotCommandScope, languageCode string) map[string]any {
	body := map[string]any{}
	if scope != nil {
		body["scope"] = map[string]any{"type": scope.Type}
	}
	if languageCode != "" {
		body["language_code"] = languageCode
	}
	return body
}

func invalidCommands(code, why string) error {
	return &UsageError{Message: code + ": " + why}
}
