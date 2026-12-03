package ext

import (
	"errors"
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
)

func Test_botMapping(t *testing.T) {
	bm := botMapping{}
	b := &gotgbot.Bot{
		User:      gotgbot.User{},
		Token:     "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{},
	}

	var origBdata *botData
	t.Run("addBot", func(t *testing.T) {
		// check that bots can be added fine
		var err error
		origBdata, err = bm.addPollingBot(b, nil)
		if err != nil {
			t.Errorf("expected to be able to add a new bot fine: %s", err.Error())
			t.FailNow()
		}
		if len(bm.getBots()) != 1 {
			t.Errorf("expected 1 bot, got %d", len(bm.getBots()))
			t.FailNow()
		}
	})

	t.Run("doubleAdd", func(t *testing.T) {
		// Adding the same bot twice should fail
		_, err := bm.addPollingBot(b, nil)
		if err == nil {
			t.Errorf("adding the same bot twice should throw an error")
			t.FailNow()
		}
		if len(bm.getBots()) != 1 {
			t.Errorf("expected only haveing 1 bot when adding a duplicate, but got %d", len(bm.getBots()))
			t.FailNow()
		}
	})

	t.Run("getBot", func(t *testing.T) {
		// check that bot data is correct
		bdata, ok := bm.getBot(b.Token)
		if !ok {
			t.Errorf("failed to get bot with token %s", b.Token)
			t.FailNow()
		}
		if bdata.stopUpdates != origBdata.stopUpdates {
			t.Errorf("stopUpdates channel was not the same")
			t.FailNow()
		}
		if bdata.updateChan != origBdata.updateChan {
			t.Errorf("update channel was not the same")
			t.FailNow()
		}
	})

	t.Run("removeBot", func(t *testing.T) {
		// check that bot cant be removed
		_, ok := bm.removeBot(b.Token)
		if !ok {
			t.Errorf("failed to remove bot with token %s", b.Token)
			t.FailNow()
		}

		_, ok = bm.getBot(b.Token)
		if ok {
			t.Errorf("bot with token %s should be gone", b.Token)
			t.FailNow()
		}
	})

}

func Test_botData_isUpdateChannelStopped(t *testing.T) {
	bm := botMapping{}
	b := &gotgbot.Bot{
		User:      gotgbot.User{},
		Token:     "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{},
	}

	ctxCancelled := false
	bData, err := bm.addPollingBot(b, func() {
		ctxCancelled = true
	})
	if err != nil {
		t.Errorf("bot with token %s should not have failed to be added", b.Token)
		return
	}
	if bData.shouldStopUpdates() {
		t.Errorf("bot with token %s should not be stopped yet", b.Token)
		return
	}

	bData.stop()
	if !bData.shouldStopUpdates() {
		t.Errorf("bot with token %s should be stopped", b.Token)
		return
	}
	if !ctxCancelled {
		t.Errorf("bot with token %s should have a cancelled context ", b.Token)
	}
}

func Test_botMapping_rootWebhookAndPollingCoexistence(t *testing.T) {
	bm := botMapping{}
	wh1 := &gotgbot.Bot{Token: "WEBHOOK_1", BotClient: &gotgbot.BaseBotClient{}}
	wh2 := &gotgbot.Bot{Token: "WEBHOOK_2", BotClient: &gotgbot.BaseBotClient{}}
	poll := &gotgbot.Bot{Token: "POLLING_1", BotClient: &gotgbot.BaseBotClient{}}

	if _, err := bm.addWebhookBot(wh1, "/", ""); err != nil {
		t.Fatalf("addWebhookBot root: %v", err)
	}
	if _, err := bm.addWebhookBot(wh2, "/", ""); !errors.Is(err, ErrBotUrlPathAlreadyExists) {
		t.Fatalf("duplicate root webhook err = %v, want %v", err, ErrBotUrlPathAlreadyExists)
	}
	if _, err := bm.addPollingBot(poll, nil); err != nil {
		t.Fatalf("addPollingBot: %v", err)
	}
	if _, ok := bm.removeBot(poll.Token); !ok {
		t.Fatal("removeBot(polling) = false, want true")
	}

	bData, ok := bm.getBotFromURL("")
	if !ok || bData.bot.Token != wh1.Token {
		t.Fatalf("getBotFromURL(\"\") = (%q, %v), want (%q, true)", bData.bot.Token, ok, wh1.Token)
	}
}
