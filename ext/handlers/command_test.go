package handlers

import (
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
)

func TestCheckMessage(t *testing.T) {
	bot := &gotgbot.Bot{BotFullInfo: gotgbot.BotFullInfo{
		Username:        "MyBot",
		ActiveUsernames: []string{"MyBot", "secondaryBot"},
	}}

	c := Command{Triggers: []rune{'!'}, Command: "start"}

	tests := []struct {
		name        string
		text        string
		richMessage *gotgbot.RichMessage
		want        bool
	}{
		{name: "matching command", text: "!start", want: true},
		{name: "matching command with target", text: "!start@MyBot", want: true},
		{name: "wrong bot target", text: "!start@OtherBot", want: false},
		{name: "secondary username", text: "!start@secondaryBot", want: true},
		{name: "wrong command", text: "!stop", want: false},
		{name: "no trigger", text: "start", want: false},
		{name: "empty text", text: "", want: false},
		{name: "whitespace only", text: "   ", want: false},
		{name: "command case insensitive", text: "!START", want: true}, // Command should be case-insensitive
		{name: "bot username case insensitive", text: "!start@mybot", want: true},
		{name: "rich message / command", richMessage: &gotgbot.RichMessage{
			Blocks: []gotgbot.RichBlock{
				gotgbot.RichBlockParagraph{Text: gotgbot.RichTextBotCommand{
					Text:       gotgbot.RichTextString("/start"),
					BotCommand: "start",
				}},
			},
		}, want: false}, // Only have ! enabled as a trigger
		{name: "rich message ! command", richMessage: &gotgbot.RichMessage{
			Blocks: []gotgbot.RichBlock{
				gotgbot.RichBlockParagraph{Text: gotgbot.RichTextString("!start")},
			},
		}, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := &gotgbot.Message{Text: tt.text, RichMessage: tt.richMessage}
			got := c.checkMessage(bot, msg)
			if got != tt.want {
				t.Errorf("checkMessage(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}

func TestExtractCommand(t *testing.T) {
	c := Command{Triggers: []rune{'!', '/', '?'}}

	tests := []struct {
		name    string
		command string
		want    string
	}{
		// Basic cases
		{"ascii trigger match", "!hello", "hello"},
		{"second trigger match", "/hello", "hello"},
		{"third trigger match", "?hello", "hello"},
		{"no match", "hello", ""},
		{"unrecognised trigger", "$hello", ""},

		// Edge cases
		{"empty string", "", ""},
		{"trigger only", "!", ""},
		{"trigger with spaces", "! hello", " hello"},

		// Multi-byte rune triggers
		{"multibyte no match", "你好", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := c.extractCommand(tt.command)
			if got != tt.want {
				t.Errorf("extractCommand(%q) = %q, want %q", tt.command, got, tt.want)
			}
		})
	}
}

func TestExtractCommandMultibyteTrigger(t *testing.T) {
	c := Command{Triggers: []rune{'你'}}
	got := c.extractCommand("你好")
	if got != "好" {
		t.Errorf("expected 好, got %q", got)
	}
}

func TestCheckMessageRichCommand(t *testing.T) {
	bot := &gotgbot.Bot{BotFullInfo: gotgbot.BotFullInfo{
		Username:        "MyBot",
		ActiveUsernames: []string{"MyBot", "secondaryBot"},
	}}

	// Telegram sets BotCommand to the full command text without the leading slash, so it includes any bot username.
	// Matching uses the rendered Text instead.
	botCommand := func(cmd string) gotgbot.RichText {
		return gotgbot.RichTextBotCommand{Text: gotgbot.RichTextString("/" + cmd), BotCommand: cmd}
	}

	tests := []struct {
		name string
		text gotgbot.RichText
		want bool
	}{
		{name: "matching command", text: botCommand("start"), want: true},
		{name: "matching command with target", text: botCommand("start@MyBot"), want: true},
		{name: "secondary username", text: botCommand("start@secondaryBot"), want: true},
		{name: "wrong bot target", text: botCommand("start@OtherBot"), want: false},
		{name: "wrong command", text: botCommand("stop"), want: false},
		{name: "matches text, not bot_command", text: gotgbot.RichTextBotCommand{
			Text:       gotgbot.RichTextString("/start"),
			BotCommand: "stop",
		}, want: true},
		{name: "command case insensitive", text: botCommand("START"), want: true},
		{name: "command with target and args", text: gotgbot.RichTextArray{
			botCommand("start@MyBot"),
			gotgbot.RichTextString(" arg"),
		}, want: true},
		{name: "command not at the start", text: gotgbot.RichTextArray{
			gotgbot.RichTextString("use "),
			botCommand("start"),
		}, want: false},
		{name: "custom trigger with args", text: gotgbot.RichTextString("!start arg"), want: true},
		{name: "custom trigger with target", text: gotgbot.RichTextString("!start@MyBot"), want: true},
		{name: "custom trigger with wrong bot target", text: gotgbot.RichTextString("!start@OtherBot"), want: false},
		{name: "empty text", text: gotgbot.RichTextString(""), want: false},
		{name: "empty array", text: gotgbot.RichTextArray{}, want: false},
	}

	c := NewCommand("start", nil).SetTriggers([]rune("/!"))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := &gotgbot.Message{RichMessage: &gotgbot.RichMessage{
				Blocks: []gotgbot.RichBlock{gotgbot.RichBlockParagraph{Text: tt.text}},
			}}
			if got := c.checkMessage(bot, msg); got != tt.want {
				t.Errorf("checkMessage() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCheckMessageTriggerCaseInsensitive(t *testing.T) {
	// Text is lowercased before trigger matching.
	bot := &gotgbot.Bot{BotFullInfo: gotgbot.BotFullInfo{Username: "MyBot"}}

	lower := Command{Triggers: []rune{'x'}, Command: "start"}
	if !lower.checkMessage(bot, &gotgbot.Message{Text: "Xstart"}) {
		t.Errorf("expected lowercase trigger to match uppercase text")
	}

	upper := Command{Triggers: []rune{'X'}, Command: "start"}
	if upper.checkMessage(bot, &gotgbot.Message{Text: "Xstart"}) {
		t.Errorf("expected uppercase trigger not to match")
	}
}

func BenchmarkCheckMessage(b *testing.B) {
	bot := &gotgbot.Bot{BotFullInfo: gotgbot.BotFullInfo{Username: "MyBot"}}
	c := NewCommand("start", nil)

	richNonCommand := &gotgbot.RichMessage{Blocks: []gotgbot.RichBlock{
		gotgbot.RichBlockParagraph{Text: gotgbot.RichTextArray{
			gotgbot.RichTextBold{Text: gotgbot.RichTextString("Hello")},
			gotgbot.RichTextString(" there, this is a fairly normal message which is not a command at all."),
		}},
	}}

	cases := []struct {
		name string
		msg  *gotgbot.Message
	}{
		{"plain non-command", &gotgbot.Message{Text: "Hello There, this is a fairly normal message which is not a command at all."}},
		{"plain command", &gotgbot.Message{Text: "/Start@MyBot some args"}},
		{"rich non-command", &gotgbot.Message{RichMessage: richNonCommand}},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c.checkMessage(bot, tc.msg)
			}
		})
	}
}
