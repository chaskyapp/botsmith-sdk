package chaskybot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// MaxAudioBytes is the server's limit per audio: 25 MB. A larger file is
// refused locally, before any request.
const MaxAudioBytes int64 = 25 << 20

// AudioList is a list in Chasky's audio library. It belongs to the person who
// asked the bot for it, is born private and counts against their space.
type AudioList struct {
	ListID  string `json:"list_id"`
	Name    string `json:"name"`
	OwnerID UserID `json:"owner_id"`
}

// Audio is one audio of a list.
type Audio struct {
	TrackID string `json:"track_id"`
	ListID  string `json:"list_id"`
	Title   string `json:"title"`
	// Duration is in seconds.
	Duration float64 `json:"duration"`
	MimeType string  `json:"mime_type"`
	FileSize int64   `json:"file_size"`
}

// CreateAudioListParams are createAudioList's fields.
type CreateAudioListParams struct {
	// MessageID is the message a person wrote to this bot asking for the list:
	// in the private chat, or a mention or a reply to the bot in a group, sent
	// in the last 24 hours. Who sent it owns the list; a bot cannot name
	// anyone else.
	MessageID MessageID
	// Name is up to 60 characters.
	Name string
}

// CreateAudioList creates a list for whoever sent MessageID, with this bot
// authorized to add to it. Personal bots only.
//
// One message gives one list: the same call again answers the list already
// made, so it is safe to resend. A message older than 24 hours is 400
// MESSAGE_TOO_OLD, and one that was not addressed to the bot is 404
// MESSAGE_NOT_FOUND.
func (c *Client) CreateAudioList(ctx context.Context, p CreateAudioListParams) (*AudioList, error) {
	if p.MessageID == "" {
		return nil, &UsageError{Message: "createAudioList requires a MessageID"}
	}
	if strings.TrimSpace(p.Name) == "" {
		return nil, &UsageError{Message: "createAudioList requires a non-empty name"}
	}
	var list AudioList
	body := map[string]any{"message_id": p.MessageID, "name": p.Name}
	if err := c.call(ctx, "createAudioList", body, nil, &list); err != nil {
		return nil, err
	}
	return &list, nil
}

// AddAudioToListParams are addAudioToList's fields; Audio is streamed.
type AddAudioToListParams struct {
	// ListID is a list that authorizes this bot.
	ListID string
	// Title is up to 120 characters.
	Title string
	// Duration is the length of the audio, declared by the bot and sent in
	// whole seconds, rounded up.
	Duration time.Duration
	// Audio is an m4a, mp3, aac or wav file of up to 25 MB, built as for
	// SendDocument. The server reads the format from the bytes.
	Audio InputFile
	// IdempotencyKey is managed by the runtime; see G4.
	IdempotencyKey string
}

// AddAudioToList uploads an audio into a list that authorizes this bot. The
// audio counts against the space of the list's owner.
//
// A list that is already shared takes no audio from a bot: 403
// AUDIO_LIST_SHARED. A list that does not authorize this bot, or does not
// exist, is 404 AUDIO_LIST_NOT_FOUND. A resend with the same IdempotencyKey
// answers the audio already added.
func (c *Client) AddAudioToList(ctx context.Context, p AddAudioToListParams) (*Audio, error) {
	file := p.Audio
	switch {
	case p.ListID == "":
		return nil, &UsageError{Message: "addAudioToList requires a ListID"}
	case strings.TrimSpace(p.Title) == "":
		return nil, &UsageError{Message: "addAudioToList requires a non-empty title"}
	case p.Duration <= 0:
		return nil, &UsageError{Message: "addAudioToList requires a positive Duration"}
	case file.Open == nil:
		return nil, &UsageError{Message: "addAudioToList requires an Audio with Open"}
	case file.Size > MaxAudioBytes:
		return nil, &UsageError{Message: fmt.Sprintf(
			"AUDIO_TOO_LARGE: %s is %d bytes; the limit is %d (25 MB)", file.Name, file.Size, MaxAudioBytes)}
	case file.Size <= 0:
		return nil, &UsageError{Message: fmt.Sprintf("FILE_REQUIRED: %s is empty", file.Name)}
	}
	seconds := int64((p.Duration + time.Second - 1) / time.Second)
	fields := [][2]string{
		{"list_id", p.ListID},
		{"title", p.Title},
		{"duration", strconv.FormatInt(seconds, 10)},
	}
	var headers map[string]string
	if p.IdempotencyKey != "" {
		headers = map[string]string{"Idempotency-Key": p.IdempotencyKey}
	}
	var audio Audio
	if err := c.sendFile(ctx, "addAudioToList", "audio", fields, file, headers, &audio); err != nil {
		return nil, err
	}
	return &audio, nil
}
