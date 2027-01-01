package handlers

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
)

// Command is the go-to handler for setting up Commands in your bot. By default, it will use telegram-native commands
// that start with a forward-slash (/), but it can be customised to react to any message starting with a character.
//
// For example, a command handler on "help" with the triggers []rune("/!,") would trigger for "/help", "!help", or ",help".
type Command struct {
	Triggers     []rune
	AllowEdited  bool
	AllowChannel bool
	AllowBot     bool
	Command      string // set to a lowercase value for case-insensitivity
	Response     Response
}

// NewCommand creates a new case-insensitive command.
// By default, commands do not work on edited messages, or channel posts. These can be enabled by setting the
// AllowEdited and AllowChannel fields respectively.
func NewCommand(c string, r Response) Command {
	return Command{
		Triggers:     []rune{'/'},
		AllowEdited:  false,
		AllowChannel: false,
		AllowBot:     false,
		Command:      strings.ToLower(c),
		Response:     r,
	}
}

// SetAllowEdited Enables edited messages for this handler.
func (c Command) SetAllowEdited(allow bool) Command {
	c.AllowEdited = allow
	return c
}

// SetAllowChannel Enables channel messages for this handler.
func (c Command) SetAllowChannel(allow bool) Command {
	c.AllowChannel = allow
	return c
}

// SetAllowBot Enables bot messages for this handler.
func (c Command) SetAllowBot(allow bool) Command {
	c.AllowBot = allow
	return c
}

// SetTriggers sets the list of triggers to be used with this command.
func (c Command) SetTriggers(triggers []rune) Command {
	c.Triggers = triggers
	return c
}

func (c Command) CheckUpdate(b *gotgbot.Bot, ctx *ext.Context) bool {
	if ctx.EffectiveSender != nil && ctx.EffectiveSender.IsBot() && !c.AllowBot {
		return false
	}

	if ctx.Message != nil {
		return c.checkMessage(b, ctx.Message)
	}

	// if no edits and message is edited
	if c.AllowEdited && ctx.EditedMessage != nil {
		return c.checkMessage(b, ctx.EditedMessage)
	}
	// if no channel and message is channel message
	if c.AllowChannel && ctx.ChannelPost != nil {
		return c.checkMessage(b, ctx.ChannelPost)
	}
	// if no channel, no edits, and post is edited
	if c.AllowChannel && c.AllowEdited && ctx.EditedChannelPost != nil {
		return c.checkMessage(b, ctx.EditedChannelPost)
	}

	return false
}

func (c Command) HandleUpdate(b *gotgbot.Bot, ctx *ext.Context) error {
	return c.Response(b, ctx)
}

func (c Command) Name() string {
	return "command_" + c.Command
}

func (c Command) checkMessage(b *gotgbot.Bot, msg *gotgbot.Message) bool {
	if rich := msg.RichMessage; rich != nil {
		return c.matchesText(b, richCommandText(rich))
	}

	text := msg.GetText()
	if text == "" {
		return false
	}

	ents := msg.GetEntities()
	if len(ents) != 0 && ents[0].Offset == 0 && ents[0].Type != gotgbot.MessageEntityTypeBotCommand {
		return false
	}

	return c.matchesText(b, text)
}

// matchesText checks whether the first word of the text is this command, and that it doesn't target another bot.
func (c Command) matchesText(b *gotgbot.Bot, text string) bool {
	// Cheap early exit for non-commands; lowercased to match the ToLower below.
	first, _ := utf8.DecodeRuneInString(text)
	if !slices.Contains(c.Triggers, unicode.ToLower(first)) {
		return false
	}

	// Find the end of the first field without scanning the whole string
	end := strings.IndexAny(text, " \t\n\v\f\r")
	var firstField string
	if end == -1 {
		firstField = text
	} else {
		firstField = text[:end]
	}

	cmdText, target, hasTarget := strings.Cut(strings.ToLower(firstField), "@")

	// If the command targets a specific bot, ensure it's this one
	if hasTarget && !b.MatchesUsername(target) {
		return false
	}

	command := c.extractCommand(cmdText)
	return command != "" && command == c.Command
}

func (c Command) extractCommand(command string) string {
	first, size := utf8.DecodeRuneInString(command)
	if slices.Contains(c.Triggers, first) {
		return command[size:]
	}
	return ""
}

// richCommandText returns the text of the first node of a rich message, which is where a command would be.
func richCommandText(rm *gotgbot.RichMessage) string {
	if len(rm.Blocks) == 0 {
		return ""
	}

	paragraph, ok := rm.Blocks[0].(gotgbot.RichBlockParagraph)
	if !ok {
		return ""
	}
	return richNodeCommandText(paragraph.Text)
}

func richNodeCommandText(rt gotgbot.RichText) string {
	switch v := rt.(type) {
	case gotgbot.RichTextArray:
		if len(v) == 0 {
			return ""
		}
		return richNodeCommandText(v[0])

	case gotgbot.RichTextString:
		return string(v)

	case gotgbot.RichTextBotCommand:
		return gotgbot.RichTextContent(v) // rendered token, e.g. "/start@mybot"
	}
	return ""
}
