package ext

import (
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
)

func newTestBot() *gotgbot.Bot {
	return &gotgbot.Bot{
		BotFullInfo: gotgbot.BotFullInfo{Id: 1, IsBot: true, FirstName: "TestBot"},
	}
}

func TestNewContext_PurchasedPaidMedia(t *testing.T) {
	const userID = 12345

	ctx := NewContext(newTestBot(), &gotgbot.Update{
		PurchasedPaidMedia: &gotgbot.PaidMediaPurchased{
			From:             gotgbot.User{Id: userID, FirstName: "Buyer"},
			PaidMediaPayload: "payload",
		},
	}, nil)

	if ctx.EffectiveUser == nil || ctx.EffectiveUser.Id != userID {
		t.Fatalf("expected EffectiveUser.Id = %d, got %v", userID, ctx.EffectiveUser)
	}
	if ctx.EffectiveSender == nil || ctx.EffectiveSender.Id() != userID {
		t.Fatalf("expected EffectiveSender.Id = %d, got %v", userID, ctx.EffectiveSender)
	}
}

func TestNewContext_WidgetQuery(t *testing.T) {
	const userID = 12345
	const chatID = -100123

	ctx := NewContext(newTestBot(), &gotgbot.Update{
		WidgetQuery: &gotgbot.WidgetQuery{
			Id:   "wq_123",
			From: gotgbot.User{Id: userID, FirstName: "Alice"},
			Chat: &gotgbot.Chat{Id: chatID, Type: "supergroup"},
			Data: "action_test",
		},
	}, nil)

	if ctx.EffectiveUser == nil || ctx.EffectiveUser.Id != userID {
		t.Fatalf("expected EffectiveUser.Id = %d, got %v", userID, ctx.EffectiveUser)
	}
	if ctx.EffectiveChat == nil || ctx.EffectiveChat.Id != chatID {
		t.Fatalf("expected EffectiveChat.Id = %d, got %v", chatID, ctx.EffectiveChat)
	}
	if ctx.EffectiveSender == nil || ctx.EffectiveSender.Id() != userID {
		t.Fatalf("expected EffectiveSender.Id = %d, got %v", userID, ctx.EffectiveSender)
	}
}

func TestNewContext_SharedWidgetQuery(t *testing.T) {
	const userID = 67890
	ctx := NewContext(newTestBot(), &gotgbot.Update{
		SharedWidgetQuery: &gotgbot.SharedWidgetQuery{
			Id:       "swq_456",
			From:     gotgbot.User{Id: userID, FirstName: "Bob"},
			Data:     "shared_action",
			WidgetId: "w_1",
		},
	}, nil)
	if ctx.EffectiveUser == nil || ctx.EffectiveUser.Id != userID {
		t.Fatalf("expected EffectiveUser.Id = %d, got %v", userID, ctx.EffectiveUser)
	}
}
