package admin

import (
	"encoding/json"
	"testing"
)

// The owner's consent to hear other bots travels in the owner view; absent
// means not consented, so a bot that never chose hears no bot.
func TestBotViewCarriesAcceptBotMessages(t *testing.T) {
	var view BotView
	if err := json.Unmarshal([]byte(`{"id":"b1","acceptBotMessages":true}`), &view); err != nil {
		t.Fatal(err)
	}
	if !view.AcceptBotMessages {
		t.Error("acceptBotMessages did not reach BotView")
	}
	var absent BotView
	if err := json.Unmarshal([]byte(`{"id":"b1"}`), &absent); err != nil {
		t.Fatal(err)
	}
	if absent.AcceptBotMessages {
		t.Error("an absent acceptBotMessages must read as false")
	}
}

func TestConsentCommands(t *testing.T) {
	if CommandAcceptBotMessages != "acceptbotmessages" || CommandRefuseBotMessages != "refusebotmessages" {
		t.Errorf("got %q and %q", CommandAcceptBotMessages, CommandRefuseBotMessages)
	}
}
