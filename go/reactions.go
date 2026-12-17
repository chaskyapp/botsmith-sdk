package chaskybot

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxReactionCodePoints is the server's ceiling on code points in one
// reaction key.
const MaxReactionCodePoints = 16

// canonicalKey: each piece is 0x, then 1 to 6 upper-case hex digits with no
// leading zero; pieces are joined by exactly one space.
var canonicalKey = regexp.MustCompile(`^0x[1-9A-F][0-9A-F]{0,5}( 0x[1-9A-F][0-9A-F]{0,5})*$`)

// ReactionKey turns an emoji into the key reactions travel as (G17): each code
// point as 0x and upper-case hex without padding, joined by one space. "👍🏽"
// is "0x1F44D 0x1F3FD" and "❤️" is "0x2764 0xFE0F".
//
// A canonical key is returned as is, so a key can be passed where an emoji is
// expected. Anything else starting with 0x looks like a key and is not one: it
// is refused instead of being read as text, which would react with the
// characters 0x1f44d rather than a thumbs up. The empty string stays empty: it
// removes the bot's reaction.
//
// The error is a *UsageError whose message starts with INVALID_CODE_POINT,
// returned before any request, for exactly what the server refuses: more than
// 16 code points, a control character, a bidirectional control, or text that
// is not valid UTF-8 (which is where a lone surrogate shows up in Go).
func ReactionKey(reaction string) (string, error) {
	if reaction == "" {
		return "", nil
	}
	if !utf8.ValidString(reaction) {
		return "", invalidReaction(reaction, "not valid UTF-8, so not a Unicode scalar value")
	}
	var points []rune
	if strings.HasPrefix(reaction, "0x") || strings.HasPrefix(reaction, "0X") {
		if !canonicalKey.MatchString(reaction) {
			return "", invalidReaction(reaction, "a key must be 0x and upper-case hex without leading zeros, joined by one space")
		}
		for _, piece := range strings.Split(reaction, " ") {
			n, err := strconv.ParseUint(piece[2:], 16, 32)
			if err != nil {
				return "", invalidReaction(reaction, "not a number")
			}
			// Above the Unicode range there is no rune to hold it.
			if n > utf8.MaxRune {
				return "", invalidReaction(reaction, "not a Unicode scalar value")
			}
			points = append(points, rune(n))
		}
	} else {
		// Ranging over a string walks code points, not bytes: a ZWJ sequence
		// is several of them and each one is part of the key.
		points = []rune(reaction)
	}
	if len(points) > MaxReactionCodePoints {
		return "", invalidReaction(reaction, fmt.Sprintf("at most %d code points, got %d", MaxReactionCodePoints, len(points)))
	}
	pieces := make([]string, len(points))
	for i, p := range points {
		// A surrogate written as a key (0xD800) is as invalid as a raw one.
		if p >= 0xD800 && p <= 0xDFFF {
			return "", invalidReaction(reaction, "not a Unicode scalar value")
		}
		if p < 0x20 || isBidiControl(p) {
			return "", invalidReaction(reaction, "control characters are not part of any emoji")
		}
		pieces[i] = "0x" + strings.ToUpper(strconv.FormatInt(int64(p), 16))
	}
	return strings.Join(pieces, " "), nil
}

// reactionFor is what a reaction travels as for this token (G17). A personal
// bot sends the code-point key. An organization bot's server validates a real
// emoji and rejects a 0x key, so it sends the emoji: what the author wrote, or
// the one a canonical key names. Both go through ReactionKey first, so what is
// refused for one kind is refused for the other.
func reactionFor(token, reaction string) (string, error) {
	key, err := ReactionKey(reaction)
	if err != nil || !strings.HasPrefix(token, SmithTokenPrefix) {
		return key, err
	}
	var emoji strings.Builder
	for _, piece := range strings.Fields(key) {
		n, _ := strconv.ParseUint(piece[2:], 16, 32) // canonical by now
		emoji.WriteRune(rune(n))
	}
	return emoji.String(), nil
}

// isBidiControl is Unicode's Bidi_Control set: they reorder the text around
// the chip.
func isBidiControl(r rune) bool {
	switch {
	case r == 0x061C, r == 0x200E, r == 0x200F:
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

func invalidReaction(reaction, why string) error {
	return &UsageError{Message: fmt.Sprintf("%s: %q is not a reaction (%s)", DescInvalidCodePoint, reaction, why)}
}
