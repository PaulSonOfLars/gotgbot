package gotgbot

import (
	"reflect"
	"testing"
)

func TestParseEntityTypes(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		entities []MessageEntity
		accepted map[string]struct{}
		want     []ParsedMessageEntity
	}{
		{
			name:     "ascii",
			text:     "/start hello #tag",
			entities: []MessageEntity{{Type: "bot_command", Offset: 0, Length: 6}, {Type: "hashtag", Offset: 13, Length: 4}},
			want: []ParsedMessageEntity{
				{MessageEntity: MessageEntity{Type: "bot_command", Offset: 0, Length: 6}, Text: "/start"},
				{MessageEntity: MessageEntity{Type: "hashtag", Offset: 13, Length: 4}, Text: "#tag"},
			},
		}, {
			name:     "emoji and multibyte before entities",
			text:     "😀 héllo 世界 https://example.com",
			entities: []MessageEntity{{Type: "bold", Offset: 3, Length: 5}, {Type: "url", Offset: 12, Length: 19}},
			want: []ParsedMessageEntity{
				{MessageEntity: MessageEntity{Type: "bold", Offset: 5, Length: 6}, Text: "héllo"},
				{MessageEntity: MessageEntity{Type: "url", Offset: 19, Length: 19, Url: "https://example.com"}, Text: "https://example.com"},
			},
		}, {
			name:     "emoji inside entity",
			text:     "a 😀😀 b",
			entities: []MessageEntity{{Type: "italic", Offset: 2, Length: 4}},
			want: []ParsedMessageEntity{
				{MessageEntity: MessageEntity{Type: "italic", Offset: 2, Length: 8}, Text: "😀😀"},
			},
		}, {
			name:     "nested entities",
			text:     "😀 bold and italic",
			entities: []MessageEntity{{Type: "bold", Offset: 3, Length: 15}, {Type: "italic", Offset: 12, Length: 6}},
			want: []ParsedMessageEntity{
				{MessageEntity: MessageEntity{Type: "bold", Offset: 5, Length: 15}, Text: "bold and italic"},
				{MessageEntity: MessageEntity{Type: "italic", Offset: 14, Length: 6}, Text: "italic"},
			},
		}, {
			name:     "unsorted entities",
			text:     "😀 one two",
			entities: []MessageEntity{{Type: "bold", Offset: 7, Length: 3}, {Type: "italic", Offset: 3, Length: 3}},
			want: []ParsedMessageEntity{
				{MessageEntity: MessageEntity{Type: "bold", Offset: 9, Length: 3}, Text: "two"},
				{MessageEntity: MessageEntity{Type: "italic", Offset: 5, Length: 3}, Text: "one"},
			},
		}, {
			name:     "filtered",
			text:     "/start #tag",
			entities: []MessageEntity{{Type: "bot_command", Offset: 0, Length: 6}, {Type: "hashtag", Offset: 7, Length: 4}},
			accepted: map[string]struct{}{"hashtag": {}},
			want: []ParsedMessageEntity{
				{MessageEntity: MessageEntity{Type: "hashtag", Offset: 7, Length: 4}, Text: "#tag"},
			},
		}, {
			name:     "nothing accepted",
			text:     "/start",
			entities: []MessageEntity{{Type: "bot_command", Offset: 0, Length: 6}},
			accepted: map[string]struct{}{"url": {}},
			want:     nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseEntityTypes(tt.text, tt.entities, tt.accepted)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
