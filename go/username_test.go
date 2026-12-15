package chaskybot

import (
	"encoding/json"
	"testing"
)

// An organization bot receives the person's handle inside the organization as
// from.username, only when the person has one. Absent is nil and "" is "": the
// SDK never fills one in nor drops the other (G9).
func TestUsernameReachesEveryUser(t *testing.T) {
	raw := json.RawMessage(`{
		"update_id": 5,
		"message": {
			"message_id": "m5",
			"from": {"id": "u1", "name": "Ana", "is_bot": false, "username": "Ana.Pérez"},
			"chat": {"id": "c-group", "type": "group", "title": "Org"},
			"date": 1795800089,
			"text": "hola",
			"reply_to_message": {"message_id": "m4", "from": {"id": "u2", "name": "Bruno", "username": ""}, "text": "?"}
		}
	}`)
	var w wireUpdate
	if err := json.Unmarshal(raw, &w); err != nil {
		t.Fatal(err)
	}
	m := w.toUpdate(raw).Message
	if m.From.Username == nil || *m.From.Username != "Ana.Pérez" {
		t.Errorf("from.username = %v, want Ana.Pérez verbatim", m.From.Username)
	}
	if u := m.ReplyTo.From.Username; u == nil || *u != "" {
		t.Errorf("reply_to.from.username = %v, want an empty string, not nil", u)
	}
}

func TestUsernameAbsentIsNil(t *testing.T) {
	raw := json.RawMessage(`{
		"update_id": 6,
		"callback_query": {"id": "cq", "from": {"id": "u1", "name": "Ana"}, "data": "x"}
	}`)
	var w wireUpdate
	if err := json.Unmarshal(raw, &w); err != nil {
		t.Fatal(err)
	}
	if u := w.toUpdate(raw).CallbackQuery.From.Username; u != nil {
		t.Errorf("username = %q, want nil when the key is absent", *u)
	}
}
