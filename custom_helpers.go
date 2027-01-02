package gotgbot

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
)

// FullName returns the user's first and last name.
func (u User) FullName() string {
	return fullName(u.FirstName, u.LastName)
}

func fullName(firstName, lastName string) string {
	if lastName == "" {
		return firstName
	}
	return firstName + " " + lastName
}

// GetLink returns the user's ID-based link for use in inline links and buttons.
func (u User) GetLink() string {
	return "tg://user?id=" + strconv.FormatInt(u.Id, 10)
}

// Mention returns a mention of the user's full name in the specified parse mode.
// In legacy Markdown, names containing a closing bracket use the user ID instead.
// If no supported parse mode is specified, it returns the full name.
func (u User) Mention(parseMode string) string {
	name := u.FullName()

	switch {
	case strings.EqualFold(parseMode, ParseModeHTML):
		return `<a href="` + u.GetLink() + `">` + html.EscapeString(name) + `</a>`
	case strings.EqualFold(parseMode, ParseModeMarkdown):
		// Legacy Markdown does not support escaping characters inside a link.
		if strings.ContainsRune(name, ']') {
			name = strconv.FormatInt(u.Id, 10)
		}
		return "[" + name + "](" + u.GetLink() + ")"
	case strings.EqualFold(parseMode, ParseModeMarkdownV2):
		return "[" + escapeContainedMDV1([]rune(name), []rune("\\_*[]()~`>#+-=|{}.!")) + "](" + u.GetLink() + ")"
	default:
		return name
	}
}

// GetLink is a helper method to easily get the message link (It will return an empty string in case of private or group chat type).
func (m Message) GetLink() string {
	return m.Chat.GetMessageLink(m.MessageId)
}

// GetLink returns the link to an inaccessible message, if available for the chat type.
func (im InaccessibleMessage) GetLink() string {
	return im.Chat.GetMessageLink(im.MessageId)
}

// GetText returns the message text, for both text messages and media messages. (Why is this not the telegram default!)
// NOTE: Does NOT handle RichMessage text - use GetRawText() for this.
func (m Message) GetText() string {
	if m.Caption != "" {
		return m.Caption
	}
	return m.Text
}

// GetRawText returns any text content from a message; be it text, media, or rich.
// Note: output depends on the rich message structure and so may not be stable.
func (m Message) GetRawText() string {
	if m.RichMessage != nil {
		return m.RichMessage.PlainText()
	}
	return m.GetText()
}

// GetEntities returns the message entities, for both text messages and media messages. (Why is this not the telegram default!)
func (m Message) GetEntities() []MessageEntity {
	if len(m.CaptionEntities) > 0 {
		return m.CaptionEntities
	}
	return m.Entities
}

// GetFileIds returns the file ID and unique file ID of the message's standalone media attachment.
// For photos, the largest size is used. Returns empty strings if the message has no standalone file.
func (m Message) GetFileIds() (fileId, fileUniqueId string) {
	switch {
	case m.Animation != nil:
		return m.Animation.FileId, m.Animation.FileUniqueId
	case m.Audio != nil:
		return m.Audio.FileId, m.Audio.FileUniqueId
	case m.Document != nil:
		return m.Document.FileId, m.Document.FileUniqueId
	case m.LivePhoto != nil:
		return m.LivePhoto.FileId, m.LivePhoto.FileUniqueId
	case len(m.Photo) > 0:
		photo := m.Photo[len(m.Photo)-1]
		return photo.FileId, photo.FileUniqueId
	case m.Sticker != nil:
		return m.Sticker.FileId, m.Sticker.FileUniqueId
	case m.Video != nil:
		return m.Video.FileId, m.Video.FileUniqueId
	case m.VideoNote != nil:
		return m.VideoNote.FileId, m.VideoNote.FileUniqueId
	case m.Voice != nil:
		return m.Voice.FileId, m.Voice.FileUniqueId
	default:
		return "", ""
	}
}

// GetFileId returns the file ID of the message's media attachment, if available.
func (m Message) GetFileId() string {
	fileId, _ := m.GetFileIds()
	return fileId
}

// GetFileUniqueId returns the unique file ID of the message's media attachment, if available.
func (m Message) GetFileUniqueId() string {
	_, fileUniqueId := m.GetFileIds()
	return fileUniqueId
}

// GetAccessibleMessage returns the message associated with the callback query if it is accessible.
func (cq CallbackQuery) GetAccessibleMessage() *Message {
	switch m := cq.Message.(type) {
	case Message:
		return &m
	case *Message:
		return m
	default:
		return nil
	}
}

// replyTo modifies a ReplyParameters by making it reply to a Message if it isn't reply to one yet.
// In the event of the ReplyParameters being nil, it instantiates one.
func (r *ReplyParameters) replyTo(m Message) *ReplyParameters {
	if r == nil {
		r = &ReplyParameters{}
	}

	if r.MessageId != 0 {
		return r
	}

	r.MessageId = m.MessageId
	return r
}

// Reply is a helper function to easily call Bot.SendMessage as a reply to an existing Message.
func (m Message) Reply(b *Bot, text string, opts *SendMessageOpts) (*Message, error) {
	return m.ReplyMessage(b, text, opts)
}

// Reply is a helper function to easily call Bot.SendMessage as a reply to an existing InaccessibleMessage.
func (im InaccessibleMessage) Reply(b *Bot, text string, opts *SendMessageOpts) (*Message, error) {
	if opts == nil {
		opts = &SendMessageOpts{}
	}

	if opts.ReplyParameters == nil || opts.ReplyParameters.MessageId == 0 {
		if opts.ReplyParameters == nil {
			opts.ReplyParameters = &ReplyParameters{}
		}
		opts.ReplyParameters.MessageId = im.MessageId
	}

	return b.SendMessage(im.Chat.Id, text, opts)
}

// ToMessage is a helper function to simplify dealing with telegram's message nonsense.
// It populates a standard message object with all of InaccessibleMessage's shared fields.
func (im InaccessibleMessage) ToMessage() *Message {
	return &Message{
		MessageId: im.MessageId,
		Date:      im.Date,
		Chat:      im.Chat,
	}
}

// ToChat is a helper function to turn a ChatFullInfo struct into a Chat.
func (c ChatFullInfo) ToChat() Chat {
	return Chat{
		Id:        c.Id,
		Type:      c.Type,
		Title:     c.Title,
		Username:  c.Username,
		FirstName: c.FirstName,
		LastName:  c.LastName,
		IsForum:   c.IsForum,
	}
}

// Name returns the chat title, or the full name of the other party in a private chat.
func (c Chat) Name() string {
	if c.Title != "" {
		return c.Title
	}
	return fullName(c.FirstName, c.LastName)
}

// IsPrivate returns true if the chat is a private chat.
func (c Chat) IsPrivate() bool {
	return c.Type == ChatTypePrivate
}

// IsGroup returns true if the chat is a basic group.
func (c Chat) IsGroup() bool {
	return c.Type == ChatTypeGroup
}

// IsSupergroup returns true if the chat is a supergroup.
func (c Chat) IsSupergroup() bool {
	return c.Type == ChatTypeSupergroup
}

// IsChannel returns true if the chat is a channel.
func (c Chat) IsChannel() bool {
	return c.Type == ChatTypeChannel
}

// GetLink returns the public link to a chat if it has a username.
func (c Chat) GetLink() string {
	if c.Username == "" {
		return ""
	}
	return "https://t.me/" + c.Username
}

// GetMessageLink returns a link to a message in the chat. Only available for supergroups and channels.
func (c Chat) GetMessageLink(messageId int64) string {
	if c.IsPrivate() || c.IsGroup() {
		return ""
	}
	if link := c.GetLink(); link != "" {
		return fmt.Sprintf("%s/%d", link, messageId)
	}
	// Message links use raw chatIds without the -100 prefix; this trims that prefix.
	rawChatId := strings.TrimPrefix(strconv.FormatInt(c.Id, 10), "-100")
	return fmt.Sprintf("https://t.me/c/%s/%d", rawChatId, messageId)
}

// SendMessage is a helper function to easily call Bot.SendMessage in a chat.
func (c Chat) SendMessage(b *Bot, text string, opts *SendMessageOpts) (*Message, error) {
	return b.SendMessage(c.Id, text, opts)
}

// Unban is a helper function to easily call Bot.UnbanChatMember in a chat.
func (c Chat) Unban(b *Bot, userId int64, opts *UnbanChatMemberOpts) (bool, error) {
	return b.UnbanChatMember(c.Id, userId, opts)
}

// Promote is a helper function to easily call Bot.PromoteChatMember in a chat.
func (c Chat) Promote(b *Bot, userId int64, opts *PromoteChatMemberOpts) (bool, error) {
	return b.PromoteChatMember(c.Id, userId, opts)
}

// URL gets the URL the file can be downloaded from.
func (f File) URL(b *Bot, opts *RequestOpts) string {
	return b.FileURL(b.Token, f.FilePath, opts)
}

// IsJoinRequest returns true if ChatMemberUpdated originated from a join request; either from a direct join, or from an invitelink.
func (cm ChatMemberUpdated) IsJoinRequest() bool {
	return cm.ViaJoinRequest || (cm.InviteLink != nil && cm.InviteLink.CreatesJoinRequest)
}

// IsAdmin returns true if the chat member is an administrator or the owner.
func (cm MergedChatMember) IsAdmin() bool {
	return cm.Status == ChatMemberStatusAdministrator || cm.Status == ChatMemberStatusCreator
}

// IsInChat returns true if the user is currently a member of the chat, including restricted members.
func (cm MergedChatMember) IsInChat() bool {
	return cm.IsAdmin() || cm.Status == ChatMemberStatusMember ||
		(cm.Status == ChatMemberStatusRestricted && cm.IsMember)
}

func (cm MergedChatMember) isOutsideChat() bool {
	return cm.Status == ChatMemberStatusLeft || cm.Status == ChatMemberStatusKicked ||
		(cm.Status == ChatMemberStatusRestricted && !cm.IsMember)
}

// IsJoin returns true if the user joined the chat.
func (cm ChatMemberUpdated) IsJoin() bool {
	return cm.OldChatMember != nil && cm.NewChatMember != nil &&
		cm.OldChatMember.MergeChatMember().isOutsideChat() && cm.NewChatMember.MergeChatMember().IsInChat()
}

// IsLeave returns true if the user left or was removed from the chat.
func (cm ChatMemberUpdated) IsLeave() bool {
	return cm.OldChatMember != nil && cm.NewChatMember != nil &&
		cm.OldChatMember.MergeChatMember().IsInChat() && cm.NewChatMember.MergeChatMember().isOutsideChat()
}

// unmarshalMaybeInaccessibleMessage is a JSON unmarshal helper to marshal the right structs into a
// MaybeInaccessibleMessage interface based on the Date field.
// This method is manually maintained due to special-case handling on the Date field rather than a specific type field.
func unmarshalMaybeInaccessibleMessage(d json.RawMessage) (MaybeInaccessibleMessage, error) {
	if len(d) == 0 {
		return nil, nil
	}

	t := struct {
		Date int64
	}{}
	err := json.Unmarshal(d, &t)
	if err != nil {
		return nil, err
	}

	// As per the docs, date is always 0 for inaccessible messages:
	// https://core.telegram.org/bots/api#inaccessiblemessage
	if t.Date == 0 {
		s := InaccessibleMessage{}
		err := json.Unmarshal(d, &s)
		if err != nil {
			return nil, err
		}
		return s, nil
	}

	s := Message{}
	err = json.Unmarshal(d, &s)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// addIfValueNotZero is a helper method to avoid having thousands of if checks for each optional value.
func addIfValueNotZero[T any](m map[string]any, k string, v T, isZero bool) {
	if isZero {
		return
	}

	m[k] = v
}

// GetInaccessibleMessage creates an InaccessibleMessage from the available reaction data.
func (mru MessageReactionUpdated) GetInaccessibleMessage() InaccessibleMessage {
	return InaccessibleMessage{
		Chat:      mru.Chat,
		MessageId: mru.MessageId,
		Date:      0, // We don't have the message date, and cannot convert this to an "accessible" message.
	}
}

func (mru MessageReactionUpdated) DeleteReaction(b *Bot, opts *DeleteMessageReactionOpts) (bool, error) {
	if opts == nil {
		opts = &DeleteMessageReactionOpts{}
	}

	if opts.UserId == 0 && opts.ActorChatId == 0 {
		if mru.User != nil {
			opts.UserId = mru.User.Id
		} else if mru.ActorChat != nil {
			opts.ActorChatId = mru.ActorChat.Id
		}
	}

	return b.DeleteMessageReaction(mru.Chat.Id, mru.MessageId, opts)
}

func (cp ChatPermissions) GetCanReactToMessages() bool {
	if cp.CanReactToMessages == nil {
		return cp.CanSendMessages
	}

	return *cp.CanReactToMessages
}

func (cp ChatPermissions) GetCanEditTag() bool {
	if cp.CanEditTag == nil {
		return cp.CanPinMessages
	}

	return *cp.CanEditTag
}

func (cp ChatPermissions) GetCanManageTopics() bool {
	if cp.CanManageTopics == nil {
		return cp.CanPinMessages
	}

	return *cp.CanManageTopics
}

func (m RichMessage) PlainText() string {
	var sb strings.Builder
	for _, block := range m.Blocks {
		sb.WriteString(RichBlockContent(block))
	}
	return sb.String()
}

func (m RichMessage) HTML() (string, []InputRichMessageMedia) {
	var r renderCtx
	for _, block := range m.Blocks {
		r.renderBlockHTML(block)
	}
	return r.sb.String(), r.media
}

func (m RichMessage) Markdown() (string, []InputRichMessageMedia) {
	var r renderCtx
	for _, block := range m.Blocks {
		r.renderBlockMarkdown(block, 0)
	}
	return r.sb.String(), r.media
}

func (bfi BotFullInfo) ToUser() User {
	return User{
		Id:        bfi.Id,
		IsBot:     bfi.IsBot,
		FirstName: bfi.FirstName,
		Username:  bfi.Username,
	}
}
