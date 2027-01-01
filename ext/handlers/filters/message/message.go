package message

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters"
)

func All(_ *gotgbot.Message) bool {
	return true
}

func FromUserID(id int64) filters.Message {
	return func(m *gotgbot.Message) bool {
		return m.From != nil && m.From.Id == id
	}
}

func FromUsername(name string) filters.Message {
	return func(m *gotgbot.Message) bool {
		return m.From != nil && m.From.Username == name
	}
}

func ChatUsername(name string) filters.Message {
	return func(m *gotgbot.Message) bool {
		return m.Chat.Username != "" && m.Chat.Username == name
	}
}

func ChatID(id int64) filters.Message {
	return func(m *gotgbot.Message) bool {
		return m.Chat.Id == id
	}
}

func ForwardFromUserID(id int64) filters.Message {
	return func(m *gotgbot.Message) bool {
		if m.ForwardOrigin == nil {
			return false
		}
		u := m.ForwardOrigin.MergeMessageOrigin().SenderUser
		return u != nil && u.Id == id
	}
}

// ForwardFromChatID matches a forwarded channel post or a message sent on behalf of a chat.
func ForwardFromChatID(id int64) filters.Message {
	return func(m *gotgbot.Message) bool {
		if m.ForwardOrigin == nil {
			return false
		}
		origin := m.ForwardOrigin.MergeMessageOrigin()
		return (origin.Chat != nil && origin.Chat.Id == id) || (origin.SenderChat != nil && origin.SenderChat.Id == id)
	}
}

func Regex(p string) (filters.Message, error) {
	r, err := regexp.Compile(p)
	if err != nil {
		return nil, fmt.Errorf("failed to compile regex: %w", err)
	}
	return func(m *gotgbot.Message) bool {
		return r.MatchString(m.GetText())
	}, nil
}

func Reply(msg *gotgbot.Message) bool {
	return msg.ReplyToMessage != nil
}

func ChatType(t string) filters.Message {
	return func(m *gotgbot.Message) bool {
		return m.Chat.Type == t
	}
}

func Private(msg *gotgbot.Message) bool {
	return msg.Chat.Type == gotgbot.ChatTypePrivate
}

func Group(msg *gotgbot.Message) bool {
	return msg.Chat.Type == gotgbot.ChatTypeGroup
}

func Supergroup(msg *gotgbot.Message) bool {
	return msg.Chat.Type == gotgbot.ChatTypeSupergroup
}

func Channel(msg *gotgbot.Message) bool {
	return msg.Chat.Type == gotgbot.ChatTypeChannel
}

func Business(msg *gotgbot.Message) bool {
	return msg.BusinessConnectionId != ""
}

func Forwarded(msg *gotgbot.Message) bool {
	return msg.ForwardOrigin != nil
}

func Text(msg *gotgbot.Message) bool {
	return msg.Text != ""
}

func HasPrefix(prefix string) filters.Message {
	return func(msg *gotgbot.Message) bool {
		return strings.HasPrefix(msg.GetText(), prefix)

	}
}

func HasSuffix(suffix string) filters.Message {
	return func(msg *gotgbot.Message) bool {
		return strings.HasSuffix(msg.GetText(), suffix)
	}
}

func Contains(contains string) filters.Message {
	return func(msg *gotgbot.Message) bool {
		return strings.Contains(msg.GetText(), contains)
	}
}

func Equal(eq string) filters.Message {
	return func(msg *gotgbot.Message) bool {
		return msg.GetText() == eq
	}
}

func Caption(msg *gotgbot.Message) bool {
	return msg.Caption != ""
}

func Command(msg *gotgbot.Message) bool {
	ents := msg.GetEntities()
	return len(ents) > 0 && ents[0].Type == gotgbot.MessageEntityTypeBotCommand && ents[0].Offset == 0
}

func Animation(msg *gotgbot.Message) bool {
	return msg.Animation != nil
}

func Audio(msg *gotgbot.Message) bool {
	return msg.Audio != nil
}

func Document(msg *gotgbot.Message) bool {
	return msg.Document != nil
}

func Photo(msg *gotgbot.Message) bool {
	return len(msg.Photo) > 0
}

func Sticker(msg *gotgbot.Message) bool {
	return msg.Sticker != nil
}

func Video(msg *gotgbot.Message) bool {
	return msg.Video != nil
}

func VideoNote(msg *gotgbot.Message) bool {
	return msg.VideoNote != nil
}

func Voice(msg *gotgbot.Message) bool {
	return msg.Voice != nil
}

func Contact(msg *gotgbot.Message) bool {
	return msg.Contact != nil
}

func Dice(msg *gotgbot.Message) bool {
	return msg.Dice != nil
}

func DiceValue(msg *gotgbot.Message, val int64) bool {
	return msg.Dice != nil && msg.Dice.Value == val
}

func Game(msg *gotgbot.Message) bool {
	return msg.Game != nil
}

func Poll(msg *gotgbot.Message) bool {
	return msg.Poll != nil
}

func Venue(msg *gotgbot.Message) bool {
	return msg.Venue != nil
}

func Location(msg *gotgbot.Message) bool {
	return msg.Location != nil
}

func NewChatMembers(msg *gotgbot.Message) bool {
	return msg.NewChatMembers != nil
}

func LeftChatMember(msg *gotgbot.Message) bool {
	return msg.LeftChatMember != nil
}

func ChatOwnerLeft(msg *gotgbot.Message) bool {
	return msg.ChatOwnerLeft != nil
}

func ChatOwnerChanged(msg *gotgbot.Message) bool {
	return msg.ChatOwnerChanged != nil
}

func PinnedMessage(msg *gotgbot.Message) bool {
	return msg.PinnedMessage != nil
}

func ViaBot(msg *gotgbot.Message) bool {
	return msg.ViaBot != nil
}

// Entities returns true if there are any text entities in the message. To check gifts/polls etc, use AnyEntities.
func Entities(m *gotgbot.Message) bool {
	return len(m.Entities) > 0
}

// Entity returns true if a specific entity is present in the message's text entities. To check gifts/polls etc, use AnyEntity.
func Entity(entType string) filters.Message {
	return func(m *gotgbot.Message) bool {
		return gotgbot.HasEntityType(m.Entities, entType)
	}
}

// CaptionEntities returns true if there are any caption entities in the message. To check gifts/polls etc, use AnyEntities.
func CaptionEntities(m *gotgbot.Message) bool {
	return len(m.CaptionEntities) > 0
}

// CaptionEntity returns true if a specific entity is present in the message's caption entities. To check gifts/polls etc, use AnyEntity.
func CaptionEntity(entType string) filters.Message {
	return func(m *gotgbot.Message) bool {
		return gotgbot.HasEntityType(m.CaptionEntities, entType)
	}
}

// AnyEntities returns true if there are any message entities present (including gifts, polls, etc).
func AnyEntities(m *gotgbot.Message) bool {
	return len(m.GetEntities()) > 0
}

// AnyEntity returns true if a specific entity type is present anywhere in the message (including gifts, polls, etc).
func AnyEntity(entType string) filters.Message {
	return func(m *gotgbot.Message) bool {
		return gotgbot.HasEntityType(m.GetEntities(), entType) || gotgbot.HasRichType(m.RichMessage, entType)
	}
}

func RichMessage(msg *gotgbot.Message) bool {
	return msg.RichMessage != nil
}

func RichEntity(entType string) filters.Message {
	return func(m *gotgbot.Message) bool {
		return gotgbot.HasRichType(m.RichMessage, entType)
	}
}

func Migrate(msg *gotgbot.Message) bool {
	return msg.MigrateFromChatId != 0 || msg.MigrateToChatId != 0
}

func MigrateFrom(msg *gotgbot.Message) bool {
	return msg.MigrateFromChatId != 0
}

func MigrateTo(msg *gotgbot.Message) bool {
	return msg.MigrateToChatId != 0
}

func ReplyMarkup(msg *gotgbot.Message) bool {
	return msg.ReplyMarkup != nil
}

func MediaGroup(msg *gotgbot.Message) bool {
	return msg.MediaGroupId != ""
}

func IsAutomaticForward(msg *gotgbot.Message) bool {
	return msg.IsAutomaticForward
}

func UsersShared(msg *gotgbot.Message) bool {
	return msg.UsersShared != nil
}

func ChatShared(msg *gotgbot.Message) bool {
	return msg.ChatShared != nil
}

func Story(msg *gotgbot.Message) bool {
	return msg.Story != nil
}

func TopicEdited(msg *gotgbot.Message) bool {
	return msg.ForumTopicEdited != nil
}

func TopicCreated(msg *gotgbot.Message) bool {
	return msg.ForumTopicCreated != nil
}

func TopicClosed(msg *gotgbot.Message) bool {
	return msg.ForumTopicClosed != nil
}

func TopicReopened(msg *gotgbot.Message) bool {
	return msg.ForumTopicReopened != nil
}

func TopicAction(msg *gotgbot.Message) bool {
	return TopicEdited(msg) || TopicCreated(msg) ||
		TopicClosed(msg) || TopicReopened(msg)
}

func SuccessfulPayment(msg *gotgbot.Message) bool {
	return msg.SuccessfulPayment != nil
}

func SuccessfulPaymentInvoicePrefix(pref string) func(msg *gotgbot.Message) bool {
	return func(msg *gotgbot.Message) bool {
		return msg.SuccessfulPayment != nil && strings.HasPrefix(msg.SuccessfulPayment.InvoicePayload, pref)
	}
}

func RefundedPayment(msg *gotgbot.Message) bool {
	return msg.RefundedPayment != nil
}

func RefundedPaymentInvoicePrefix(pref string) func(msg *gotgbot.Message) bool {
	return func(msg *gotgbot.Message) bool {
		return msg.RefundedPayment != nil && strings.HasPrefix(msg.RefundedPayment.InvoicePayload, pref)
	}
}

func Checklist(msg *gotgbot.Message) bool {
	return msg.Checklist != nil
}

func ChecklistTitleContains(s string) func(msg *gotgbot.Message) bool {
	return func(msg *gotgbot.Message) bool {
		return msg.Checklist != nil && strings.Contains(msg.Checklist.Title, s)
	}
}

func ChecklistTitleEquals(s string) func(msg *gotgbot.Message) bool {
	return func(msg *gotgbot.Message) bool {
		return msg.Checklist != nil && msg.Checklist.Title == s
	}
}

func DirectMessageTopic(msg *gotgbot.Message) bool {
	return msg.DirectMessagesTopic != nil
}

func PaidPost(msg *gotgbot.Message) bool {
	return msg.IsPaidPost
}

func SuggestedPostInfo(msg *gotgbot.Message) bool {
	return msg.SuggestedPostInfo != nil
}

// GuestBot represents messages sent by other guest bots.
func GuestBot(msg *gotgbot.Message) bool {
	return (msg.GuestBotCallerChat != nil || msg.GuestBotCallerUser != nil) && msg.GuestQueryId == ""
}

// GuestMessage represents messages sent to your bot by telegram's guestbot feature.
func GuestMessage(msg *gotgbot.Message) bool {
	return msg.GuestQueryId != ""
}

// Widget represents messages containing an HTML widget.
func Widget(msg *gotgbot.Message) bool {
	return msg != nil && msg.Widget != nil
}
