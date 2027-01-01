package message

import (
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters"
)

func TestFromFilters(t *testing.T) {
	tests := []struct {
		name     string
		filter   filters.Message
		msg      *gotgbot.Message
		expected bool
	}{
		{
			name:     "FromUserID with nil From",
			filter:   FromUserID(123),
			msg:      &gotgbot.Message{From: nil},
			expected: false,
		},
		{
			name:     "FromUserID matching ID",
			filter:   FromUserID(123),
			msg:      &gotgbot.Message{From: &gotgbot.User{Id: 123}},
			expected: true,
		},
		{
			name:     "FromUserID mismatching ID",
			filter:   FromUserID(123),
			msg:      &gotgbot.Message{From: &gotgbot.User{Id: 456}},
			expected: false,
		},
		{
			name:     "FromUsername with nil From",
			filter:   FromUsername("alice"),
			msg:      &gotgbot.Message{From: nil},
			expected: false,
		},
		{
			name:     "FromUsername matching username",
			filter:   FromUsername("alice"),
			msg:      &gotgbot.Message{From: &gotgbot.User{Username: "alice"}},
			expected: true,
		},
		{
			name:     "FromUsername mismatching username",
			filter:   FromUsername("alice"),
			msg:      &gotgbot.Message{From: &gotgbot.User{Username: "bob"}},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.filter(tt.msg)
			if got != tt.expected {
				t.Errorf("%s: got %v, want %v", tt.name, got, tt.expected)
			}
		})
	}
}

func TestWidgetFilter(t *testing.T) {
	if Widget(nil) {
		t.Errorf("expected false for nil message")
	}
	if Widget(&gotgbot.Message{}) {
		t.Errorf("expected false for message without widget")
	}
	if !Widget(&gotgbot.Message{Widget: &gotgbot.Widget{}}) {
		t.Errorf("expected true for message with widget")
	}
}

func TestForwardFromChatID(t *testing.T) {
	tests := []struct {
		name   string
		origin gotgbot.MessageOrigin
		want   bool
	}{
		{name: "matching channel", origin: gotgbot.MessageOriginChannel{Chat: gotgbot.Chat{Id: -123}}, want: true},
		{name: "different channel", origin: gotgbot.MessageOriginChannel{Chat: gotgbot.Chat{Id: -456}}},
		{name: "matching sender chat", origin: gotgbot.MessageOriginChat{SenderChat: gotgbot.Chat{Id: -123}}, want: true},
		{name: "different sender chat", origin: gotgbot.MessageOriginChat{SenderChat: gotgbot.Chat{Id: -456}}},
		{name: "user origin", origin: gotgbot.MessageOriginUser{SenderUser: gotgbot.User{Id: -123}}},
		{name: "hidden user origin", origin: gotgbot.MessageOriginHiddenUser{SenderUserName: "someone"}},
		{name: "not forwarded"},
	}
	filter := ForwardFromChatID(-123)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := filter(&gotgbot.Message{ForwardOrigin: tt.origin}); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
