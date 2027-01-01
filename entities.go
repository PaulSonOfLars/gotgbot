package gotgbot

import (
	"unicode/utf16"
	"unicode/utf8"
)

type ParsedMessageEntity struct {
	MessageEntity
	Text string `json:"text"`
}

// ParseEntity parses a single MessageEntity into a ParsedMessageEntity.
func ParseEntity(text string, entity MessageEntity) ParsedMessageEntity {
	return parseEntity(entity, &utf16Cursor{s: text})
}

// ParseEntities parses all MessageEntity items into a list of ParsedMessageEntity.
func ParseEntities(text string, entities []MessageEntity) (out []ParsedMessageEntity) {
	return ParseEntityTypes(text, entities, nil)
}

// ParseEntityTypes parses a subset of MessageEntity items into a list of ParsedMessageEntity.
func ParseEntityTypes(text string, entities []MessageEntity, accepted map[string]struct{}) (out []ParsedMessageEntity) {
	if accepted == nil && len(entities) > 0 {
		out = make([]ParsedMessageEntity, 0, len(entities))
	}

	c := utf16Cursor{s: text}
	for _, ent := range entities {
		if _, ok := accepted[ent.Type]; ok || accepted == nil {
			out = append(out, parseEntity(ent, &c))
		}
	}
	return out
}

// ParseEntities parses all message text entities into a list of ParsedMessageEntity.
func (m Message) ParseEntities() (out []ParsedMessageEntity) {
	return m.ParseEntityTypes(nil)
}

// ParseCaptionEntities parses all message caption entities into a list of ParsedMessageEntity.
func (m Message) ParseCaptionEntities() (out []ParsedMessageEntity) {
	return m.ParseCaptionEntityTypes(nil)
}

// ParseAnyEntities parses all message entities in the entire message into a list of ParsedMessageEntity.
func (m Message) ParseAnyEntities() (out []ParsedMessageEntity) {
	return m.ParseAnyEntityTypes(nil)
}

// ParseEntityTypes parses a subset of message text entities into a list of ParsedMessageEntity.
func (m Message) ParseEntityTypes(accepted map[string]struct{}) (out []ParsedMessageEntity) {
	return ParseEntityTypes(m.Text, m.Entities, accepted)
}

// ParseCaptionEntityTypes parses a subset of message caption entities into a list of ParsedMessageEntity.
func (m Message) ParseCaptionEntityTypes(accepted map[string]struct{}) (out []ParsedMessageEntity) {
	return ParseEntityTypes(m.Caption, m.CaptionEntities, accepted)
}

// ParseAnyEntityTypes parses a subset of all entities in the entire message into a list of ParsedMessageEntity.
func (m Message) ParseAnyEntityTypes(accepted map[string]struct{}) (out []ParsedMessageEntity) {
	out = append(out, m.ParseEntityTypes(accepted)...)
	out = append(out, m.ParseCaptionEntityTypes(accepted)...)
	if m.Checklist != nil {
		out = append(out, ParseEntityTypes(m.Checklist.Title, m.Checklist.TitleEntities, accepted)...)
		for _, t := range m.Checklist.Tasks {
			out = append(out, ParseEntityTypes(t.Text, t.TextEntities, accepted)...)
		}
	}
	if m.Game != nil {
		out = append(out, ParseEntityTypes(m.Game.Text, m.Game.TextEntities, accepted)...)
	}
	if m.Gift != nil {
		out = append(out, ParseEntityTypes(m.Gift.Text, m.Gift.Entities, accepted)...)
	}
	if m.Poll != nil {
		out = append(out, ParseEntityTypes(m.Poll.Question, m.Poll.QuestionEntities, accepted)...)
		out = append(out, ParseEntityTypes(m.Poll.Explanation, m.Poll.ExplanationEntities, accepted)...)
		for _, o := range m.Poll.Options {
			out = append(out, ParseEntityTypes(o.Text, o.TextEntities, accepted)...)
		}
	}
	// We do not check m.Quote, as this is not technically the current message, but the reply
	return out
}

// ParseEntity parses a single message text entity to populate text contents, URL, and offsets in UTF8.
func (m Message) ParseEntity(entity MessageEntity) ParsedMessageEntity {
	return ParseEntity(m.Text, entity)
}

// ParseCaptionEntity parses a single message caption entity to populate text contents, URL, and offsets in UTF8.
func (m Message) ParseCaptionEntity(entity MessageEntity) ParsedMessageEntity {
	return ParseEntity(m.Caption, entity)
}

// utf16Cursor converts the UTF-16 offsets used by Telegram into byte offsets, walking forward through the string.
type utf16Cursor struct {
	s        string
	byteOff  int
	utf16Off int64
}

func (c *utf16Cursor) seek(off int64) int {
	if off < c.utf16Off {
		// Entities are usually sorted by offset; restart if not.
		c.byteOff, c.utf16Off = 0, 0
	}
	for c.utf16Off < off && c.byteOff < len(c.s) {
		r, size := utf8.DecodeRuneInString(c.s[c.byteOff:])
		c.byteOff += size
		c.utf16Off += int64(utf16.RuneLen(r))
	}
	return c.byteOff
}

func parseEntity(entity MessageEntity, c *utf16Cursor) ParsedMessageEntity {
	start := c.seek(entity.Offset)
	end := *c // copy, so the cursor stays at the start for nested entities
	text := c.s[start:end.seek(entity.Offset+entity.Length)]

	if entity.Type == "url" {
		entity.Url = text
	}

	entity.Offset = int64(start)
	entity.Length = int64(len(text))

	return ParsedMessageEntity{
		MessageEntity: entity,
		Text:          text,
	}
}
