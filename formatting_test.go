package gotgbot

import (
	"reflect"
	"testing"
)

func TestUserMention(t *testing.T) {
	user := User{Id: 123456789, FirstName: "Alice", LastName: "Smith", Username: "alice"}
	tests := []struct {
		name      string
		user      User
		parseMode string
		want      string
	}{
		{
			name:      "HTML",
			user:      user,
			parseMode: ParseModeHTML,
			want:      `<a href="tg://user?id=123456789">Alice Smith</a>`,
		}, {
			name:      "HTML escaping",
			user:      User{Id: 123, FirstName: "<Alice & Bob>"},
			parseMode: "html",
			want:      `<a href="tg://user?id=123">&lt;Alice &amp; Bob&gt;</a>`,
		}, {
			name:      "Markdown",
			user:      User{Id: 123, FirstName: "Alice (Bob)"},
			parseMode: ParseModeMarkdown,
			want:      `[Alice (Bob)](tg://user?id=123)`,
		}, {
			name:      "Markdown user ID fallback",
			user:      User{Id: 123, FirstName: "[Alice]", Username: "alice"},
			parseMode: ParseModeMarkdown,
			want:      `[123](tg://user?id=123)`,
		}, {
			name:      "MarkdownV2 escaping",
			user:      User{Id: 123, FirstName: "[Alice]", LastName: `Smith_!\`},
			parseMode: ParseModeMarkdownV2,
			want:      `[\[Alice\] Smith\_\!\\](tg://user?id=123)`,
		}, {
			name:      "plain full name",
			user:      user,
			parseMode: ParseModeNone,
			want:      "Alice Smith",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.user.Mention(tt.parseMode); got != tt.want {
				t.Errorf("Mention() = %q, want %q", got, tt.want)
			}
		})
	}
}

func Test_entitiesToRichBlocks(t *testing.T) {
	type args struct {
		text     string
		entities []MessageEntity
	}
	tests := []struct {
		name string
		args args
		want []RichBlock
	}{
		{
			name: "no formatting",
			args: args{
				text:     "hello, this is some content",
				entities: nil,
			},
			want: []RichBlock{
				RichBlockParagraph{Text: RichTextString("hello, this is some content")},
			},
		}, {
			name: "basic italic formatting",
			args: args{
				text: "hello there",
				entities: []MessageEntity{{
					Type:   "italic",
					Offset: 0,
					Length: 5,
				}},
			},
			want: []RichBlock{
				RichBlockParagraph{Text: RichTextArray{
					RichTextItalic{Text: RichTextString("hello")},
					RichTextString(" there")},
				},
			},
		}, {
			name: "basic username formatting",
			args: args{
				text: "@hello there",
				entities: []MessageEntity{{
					Type:   "mention",
					Offset: 0,
					Length: 6,
				}},
			},
			want: []RichBlock{
				RichBlockParagraph{Text: RichTextArray{
					RichTextMention{Text: RichTextString("@hello"), Username: "hello"},
					RichTextString(" there")},
				},
			},
		}, {
			name: "single pre block",
			args: args{
				text: "hello",
				entities: []MessageEntity{{
					Type:   "pre",
					Offset: 0,
					Length: 5,
				}},
			},
			want: []RichBlock{
				RichBlockPreformatted{Text: RichTextString("hello")},
			},
		}, {
			name: "combined pre and italic",
			args: args{
				text: "hello there",
				entities: []MessageEntity{{
					Type:   "pre",
					Offset: 0,
					Length: 5,
				}, {
					Type:   "italic",
					Offset: 6,
					Length: 5,
				}},
			},
			want: []RichBlock{
				RichBlockPreformatted{Text: RichTextString("hello")},
				RichBlockParagraph{Text: RichTextArray{RichTextString(" "), RichTextItalic{Text: RichTextString("there")}}},
			},
		}, {
			name: "nested blockquote",
			args: args{
				text: "hello there you",
				entities: []MessageEntity{{
					Type:   "blockquote",
					Offset: 0,
					Length: 15,
				}, {
					Type:   "italic",
					Offset: 6,
					Length: 5,
				}},
			},
			want: []RichBlock{
				RichBlockBlockQuotation{Blocks: []RichBlock{
					RichBlockParagraph{Text: RichTextArray{
						RichTextString("hello "),
						RichTextItalic{Text: RichTextString("there")},
						RichTextString(" you"),
					}},
				}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := entitiesToRichBlocks(tt.args.text, tt.args.entities)
			if len(got) != len(tt.want) {
				t.Errorf("incorrect number of entities got=%d, want=%d", len(got), len(tt.want))
			}

			for idx, want := range tt.want {
				if want.GetType() != got[idx].GetType() {
					t.Errorf("incorrect type got=%s, want=%s", got[idx].GetType(), want.GetType())
				}
				if !reflect.DeepEqual(got[idx], want) {
					t.Errorf("incorrect entity got=%+v, want=%+v", got[idx], want)
				}
			}
		})
	}
}

func Test_OriginalMD_Pre(t *testing.T) {
	testCases := []struct {
		name string
		msg  Message
		want string
	}{
		{
			name: "single line pre",
			msg: Message{
				Text: "print('hello')",
				Entities: []MessageEntity{{
					Type:   "pre",
					Offset: 0,
					Length: 14,
				}},
			},
			want: "```\nprint('hello')```",
		},
		{
			name: "multiline pre",
			msg: Message{
				Text: "print('hello')\nprint('world')",
				Entities: []MessageEntity{{
					Type:   "pre",
					Offset: 0,
					Length: 29,
				}},
			},
			want: "```\nprint('hello')\nprint('world')```",
		},
		{
			name: "multiline pre with language",
			msg: Message{
				Text: "print('hello')\nprint('world')",
				Entities: []MessageEntity{{
					Type:     "pre",
					Offset:   0,
					Length:   29,
					Language: "python",
				}},
			},
			want: "```python\nprint('hello')\nprint('world')```",
		},
		{
			name: "pre with prepended newline",
			msg: Message{
				Text: "\ntest",
				Entities: []MessageEntity{{
					Type:   "pre",
					Offset: 0,
					Length: 5,
				}},
			},
			want: "```\n\ntest```",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.msg.OriginalMD()
			if got != tc.want {
				t.Errorf("OriginalMD() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSplitEdgeWhitespace(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		entType string
		wantPre string
		wantCnt string
		wantPos string
	}{
		{
			name:    "no whitespace",
			text:    "hello",
			entType: "bold",
			wantPre: "",
			wantCnt: "hello",
			wantPos: "",
		},
		{
			name:    "leading and trailing",
			text:    "  hello  ",
			entType: "bold",
			wantPre: "  ",
			wantCnt: "hello",
			wantPos: "  ",
		},
		{
			name:    "trailing tabs and spaces mixed",
			text:    "hello \t",
			entType: "bold",
			wantPre: "",
			wantCnt: "hello",
			wantPos: " \t",
		},
		{
			name:    "only spaces",
			text:    "   ",
			entType: "bold",
			wantPre: "   ",
			wantCnt: "",
			wantPos: "",
		},
		{
			name:    "newlines in pre",
			text:    "\n hello \n",
			entType: "pre",
			wantPre: "",
			wantCnt: "\n hello",
			wantPos: " \n",
		},
		{
			name:    "trailing space and newline in bold",
			text:    "bold \n",
			entType: "bold",
			wantPre: "",
			wantCnt: "bold",
			wantPos: " \n",
		},
		{
			name:    "mixed whitespace only",
			text:    " \t ",
			entType: "bold",
			wantPre: " \t ",
			wantCnt: "",
			wantPos: "",
		},
		{
			name:    "newlines in bold",
			text:    "\n hello \n",
			entType: "bold",
			wantPre: "\n ",
			wantCnt: "hello",
			wantPos: " \n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pre, cnt, post := splitEdgeWhitespace(tt.text, MessageEntity{Type: tt.entType})
			if pre != tt.wantPre || cnt != tt.wantCnt || post != tt.wantPos {
				t.Errorf("splitEdgeWhitespace(%q, %q) = (%q, %q, %q); want (%q, %q, %q)",
					tt.text, tt.entType, pre, cnt, post, tt.wantPre, tt.wantCnt, tt.wantPos)
			}
		})
	}
}
