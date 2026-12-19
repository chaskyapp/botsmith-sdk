package chaskybot

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Nothing here may reach the network: the client points nowhere, so a request
// would come back as a TransportError and not as a UsageError.
func TestAudioRefusedBeforeAnyRequest(t *testing.T) {
	c, err := NewClient(Options{Token: "bot:b1:secret", BaseURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	ok := AddAudioToListParams{ListID: "l1", Title: "Episode 1", Duration: time.Minute,
		Audio: FileFromBytes("a.mp3", []byte("ID3"))}
	big := ok
	big.Audio.Size = MaxAudioBytes + 1
	empty := ok
	empty.Audio = FileFromBytes("a.mp3", nil)
	noDuration := ok
	noDuration.Duration = 0
	noTitle := ok
	noTitle.Title = " "
	noList := ok
	noList.ListID = ""
	noFile := ok
	noFile.Audio = InputFile{}

	for name, p := range map[string]AddAudioToListParams{"big": big, "empty": empty,
		"no duration": noDuration, "no title": noTitle, "no list": noList, "no file": noFile} {
		var usage *UsageError
		if _, err := c.AddAudioToList(context.Background(), p); !errors.As(err, &usage) {
			t.Errorf("%s: got %v, want a UsageError", name, err)
		}
	}
	for _, p := range []CreateAudioListParams{{Name: "Podcast"}, {MessageID: "m1", Name: " "}} {
		var usage *UsageError
		if _, err := c.CreateAudioList(context.Background(), p); !errors.As(err, &usage) {
			t.Errorf("%+v: got %v, want a UsageError", p, err)
		}
	}
}
