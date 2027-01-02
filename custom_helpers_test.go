package gotgbot

import "testing"

func TestUserHelpers(t *testing.T) {
	user := User{Id: 123, FirstName: "Alice", LastName: "Smith"}
	if got := user.FullName(); got != "Alice Smith" {
		t.Errorf("FullName() = %q, want Alice Smith", got)
	}
	if got := user.GetLink(); got != "tg://user?id=123" {
		t.Errorf("GetLink() = %q, want tg://user?id=123", got)
	}
	user.LastName = ""
	if got := user.FullName(); got != "Alice" {
		t.Errorf("FullName() = %q, want Alice", got)
	}
}

func TestChatHelpers(t *testing.T) {
	tests := []struct {
		chat    Chat
		name    string
		link    string
		msgLink string
	}{
		{
			chat: Chat{Id: 123, Type: ChatTypePrivate, FirstName: "Alice", LastName: "Smith"},
			name: "Alice Smith",
		}, {
			chat: Chat{Id: -123, Type: ChatTypeGroup, Title: "Group"},
			name: "Group",
		}, {
			chat:    Chat{Id: -100123, Type: ChatTypeSupergroup, Title: "Supergroup"},
			name:    "Supergroup",
			msgLink: "https://t.me/c/123/42",
		}, {
			chat:    Chat{Id: -100123, Type: ChatTypeChannel, Title: "Channel", Username: "channel"},
			name:    "Channel",
			link:    "https://t.me/channel",
			msgLink: "https://t.me/channel/42",
		},
	}
	for _, tt := range tests {
		t.Run(tt.chat.Type, func(t *testing.T) {
			if got := tt.chat.Name(); got != tt.name {
				t.Errorf("Name() = %q, want %q", got, tt.name)
			}
			if got := tt.chat.GetLink(); got != tt.link {
				t.Errorf("GetLink() = %q, want %q", got, tt.link)
			}
			if got := tt.chat.GetMessageLink(42); got != tt.msgLink {
				t.Errorf("GetMessageLink() = %q, want %q", got, tt.msgLink)
			}
			if got := (Message{Chat: tt.chat, MessageId: 42}).GetLink(); got != tt.msgLink {
				t.Errorf("Message.GetLink() = %q, want %q", got, tt.msgLink)
			}
			if got := (InaccessibleMessage{Chat: tt.chat, MessageId: 42}).GetLink(); got != tt.msgLink {
				t.Errorf("InaccessibleMessage.GetLink() = %q, want %q", got, tt.msgLink)
			}
			if tt.chat.IsPrivate() != (tt.chat.Type == ChatTypePrivate) ||
				tt.chat.IsGroup() != (tt.chat.Type == ChatTypeGroup) ||
				tt.chat.IsSupergroup() != (tt.chat.Type == ChatTypeSupergroup) ||
				tt.chat.IsChannel() != (tt.chat.Type == ChatTypeChannel) {
				t.Errorf("incorrect chat type checks for %q", tt.chat.Type)
			}
		})
	}
}

func TestMessageGetFileIds(t *testing.T) {
	photos := []PhotoSize{
		{FileId: "small", FileUniqueId: "small-unique", Width: 100, Height: 100},
		{FileId: "photo", FileUniqueId: "unique", Width: 800, Height: 600},
	}
	tests := []struct {
		name    string
		message Message
		want    string
	}{
		{name: "text", message: Message{Text: "Hello"}},
		{name: "photo", message: Message{Photo: photos}, want: "photo"},
		{name: "animation", message: Message{
			Animation: &Animation{FileId: "animation", FileUniqueId: "unique"},
			Document:  &Document{FileId: "document", FileUniqueId: "document-unique"},
		}, want: "animation"},
		{name: "live photo", message: Message{
			LivePhoto: &LivePhoto{FileId: "live", FileUniqueId: "unique"},
			Photo:     photos,
		}, want: "live"},
		{name: "audio", message: Message{Audio: &Audio{FileId: "audio", FileUniqueId: "unique"}}, want: "audio"},
		{name: "document", message: Message{Document: &Document{FileId: "document", FileUniqueId: "unique"}}, want: "document"},
		{name: "sticker", message: Message{Sticker: &Sticker{FileId: "sticker", FileUniqueId: "unique"}}, want: "sticker"},
		{name: "video", message: Message{Video: &Video{FileId: "video", FileUniqueId: "unique"}}, want: "video"},
		{name: "video note", message: Message{VideoNote: &VideoNote{FileId: "video_note", FileUniqueId: "unique"}}, want: "video_note"},
		{name: "voice", message: Message{Voice: &Voice{FileId: "voice", FileUniqueId: "unique"}}, want: "voice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantUnique := "unique"
			if tt.want == "" {
				wantUnique = ""
			}
			id, uniqueId := tt.message.GetFileIds()
			if id != tt.want || uniqueId != wantUnique {
				t.Errorf("GetFileIds() = (%q, %q), want (%q, %q)", id, uniqueId, tt.want, wantUnique)
			}
			if tt.message.GetFileId() != tt.want || tt.message.GetFileUniqueId() != wantUnique {
				t.Error("individual file ID helpers returned incorrect IDs")
			}
		})
	}
}

func TestCallbackQueryGetAccessibleMessage(t *testing.T) {
	message := Message{MessageId: 42}
	for _, m := range []MaybeInaccessibleMessage{message, &message} {
		got := (CallbackQuery{Message: m}).GetAccessibleMessage()
		if got == nil || got.MessageId != message.MessageId {
			t.Errorf("GetAccessibleMessage() = %v, want message %d", got, message.MessageId)
		}
	}
	for _, m := range []MaybeInaccessibleMessage{nil, InaccessibleMessage{}, &InaccessibleMessage{}} {
		if got := (CallbackQuery{Message: m}).GetAccessibleMessage(); got != nil {
			t.Errorf("GetAccessibleMessage() = %v, want nil", got)
		}
	}
}

func TestChatMemberUpdatedMembership(t *testing.T) {
	tests := []struct {
		name  string
		old   ChatMember
		new   ChatMember
		join  bool
		leave bool
	}{
		{name: "join", old: ChatMemberLeft{}, new: ChatMemberMember{}, join: true},
		{name: "leave", old: ChatMemberMember{}, new: ChatMemberLeft{}, leave: true},
		{name: "ban", old: ChatMemberMember{}, new: ChatMemberBanned{}, leave: true},
		{name: "unban", old: ChatMemberBanned{}, new: ChatMemberLeft{}},
		{name: "promotion", old: ChatMemberMember{}, new: ChatMemberAdministrator{}},
		{name: "restriction", old: ChatMemberMember{}, new: ChatMemberRestricted{IsMember: true}},
		{name: "restricted join", old: ChatMemberRestricted{}, new: ChatMemberRestricted{IsMember: true}, join: true},
		{name: "restricted leave", old: ChatMemberRestricted{IsMember: true}, new: ChatMemberRestricted{}, leave: true},
		{name: "unknown", old: ChatMemberUnknown{}, new: ChatMemberMember{}},
		{name: "missing", new: ChatMemberMember{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			update := ChatMemberUpdated{OldChatMember: tt.old, NewChatMember: tt.new}
			if got := update.IsJoin(); got != tt.join {
				t.Errorf("IsJoin() = %t, want %t", got, tt.join)
			}
			if got := update.IsLeave(); got != tt.leave {
				t.Errorf("IsLeave() = %t, want %t", got, tt.leave)
			}
		})
	}
	for _, member := range []ChatMember{ChatMemberOwner{}, ChatMemberAdministrator{}} {
		merged := member.MergeChatMember()
		if !merged.IsAdmin() || !merged.IsInChat() {
			t.Errorf("expected member with status %q to be an admin in the chat", merged.Status)
		}
	}
}
