package gotgbot

import (
	"encoding/json"
	"testing"
)

func TestInlineQueriesHavePointers(t *testing.T) {
	// This test is somewhat ridiculous, in that it actually only tests compilation.
	// But it broke once, and I won't have it break again.

	// Future readers, this is required because inline keyboard buttons can be passed many different things.
	// One of those things, is an empty string "switch inline query" field. Go's type system sees this as an empty
	// value, so doesn't include it in the JSON marshalling, since it has an omitempty tag. We therefore use a pointer
	// here to differentiate between empty field (nil), and empty value ("").
	// Reported as a bug here: https://t.me/GotgbotChat/4537
	// Fixed here: https://github.com/PaulSonOfLars/gotgbot/pull/31, and again here https://github.com/PaulSonOfLars/gotgbot/pull/63

	stringValue := "Foo"
	_ = InlineKeyboardButton{
		Text:                         "Barr",
		SwitchInlineQuery:            nil,          // ilq can be nil
		SwitchInlineQueryCurrentChat: &stringValue, // or can be a pointer
	}
}

// TestUnmarshalMessage_UnknownRichBlockType verifies that a Message containing
// a RichBlock of a type this version of gotgbot doesn't know about unmarshals
// successfully with the unknown block preserved/skipped.
func TestUnmarshalMessage_UnknownRichBlockType(t *testing.T) {
	// Minimal Message JSON with a rich_message.blocks array containing
	// one legitimate block and one block of an unknown "type".
	raw := []byte(`{
		"message_id": 1,
		"date": 1234567890,
		"chat": {"id": 123, "type": "private"},
		"rich_message": {
			"blocks": [
				{"type": "paragraph", "text": {"text": "hello"}},
				{"type": "THIS IS NEW", "some field": [[{"some value": "test"}]]}
			]
		}
	}`)

	var msg Message
	err := json.Unmarshal(raw, &msg)
	if err != nil {
		t.Fatalf("unexpected error unmarshalling message with unknown RichBlock type: %v", err)
	}
	if len(msg.RichMessage.Blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(msg.RichMessage.Blocks))
	}
	unknown, ok := msg.RichMessage.Blocks[1].(RichBlockUnknown)
	if !ok {
		t.Fatalf("expected second block to be RichBlockUnknown, got %T", msg.RichMessage.Blocks[1])
	}
	if unknown.GetType() != "THIS IS NEW" {
		t.Fatalf("expected unknown raw type 'THIS IS NEW', got %q", unknown.GetType())
	}
}

// A typical group message update: a reply, with entities, forwarded from a user, with a pinned message.
const exampleUpdateJSON = `{
	"update_id": 123456789,
	"message": {
		"message_id": 1001,
		"from": {"id": 11111111, "is_bot": false, "first_name": "Alice", "username": "alice", "language_code": "en"},
		"chat": {"id": -1001234567890, "title": "Some Group", "username": "somegroup", "type": "supergroup"},
		"date": 1767225600,
		"forward_origin": {"type": "user", "date": 1767225000, "sender_user": {"id": 22222222, "is_bot": false, "first_name": "Bob"}},
		"reply_to_message": {
			"message_id": 1000,
			"from": {"id": 33333333, "is_bot": false, "first_name": "Carol", "username": "carol"},
			"chat": {"id": -1001234567890, "title": "Some Group", "username": "somegroup", "type": "supergroup"},
			"date": 1767225500,
			"text": "Has anyone seen the new release notes? https://example.com/notes",
			"entities": [{"type": "url", "offset": 39, "length": 25}]
		},
		"text": "/notes@MyBot yes, they look good! #release",
		"entities": [{"type": "bot_command", "offset": 0, "length": 12}, {"type": "hashtag", "offset": 34, "length": 8}]
	}
}`

func TestUnmarshalMessageInterfaceFields(t *testing.T) {
	var u Update
	if err := json.Unmarshal([]byte(exampleUpdateJSON), &u); err != nil {
		t.Fatalf("failed to unmarshal update: %v", err)
	}

	m := u.Message
	if m.MessageId != 1001 || m.From.Username != "alice" || m.Chat.Id != -1001234567890 || len(m.Entities) != 2 {
		t.Errorf("unexpected message fields: %+v", m)
	}
	if origin, ok := m.ForwardOrigin.(MessageOriginUser); !ok || origin.SenderUser.FirstName != "Bob" {
		t.Errorf("unexpected forward origin: %#v", m.ForwardOrigin)
	}
	if m.ReplyToMessage == nil || m.ReplyToMessage.From.Username != "carol" || len(m.ReplyToMessage.Entities) != 1 {
		t.Errorf("unexpected reply: %+v", m.ReplyToMessage)
	}

	// Unmarshalling into an existing message replaces it entirely.
	if err := json.Unmarshal([]byte(`{"message_id": 2, "pinned_message": {"chat": {"id": 1, "type": "private"}, "message_id": 3, "date": 0}}`), m); err != nil {
		t.Fatalf("failed to unmarshal message: %v", err)
	}
	if m.MessageId != 2 || m.Text != "" || m.From != nil || m.ForwardOrigin != nil || m.ReplyToMessage != nil {
		t.Errorf("expected previous fields to be cleared: %+v", m)
	}
	if pinned, ok := m.PinnedMessage.(InaccessibleMessage); !ok || pinned.MessageId != 3 {
		t.Errorf("unexpected pinned message: %#v", m.PinnedMessage)
	}
}
