package gotgbot

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func Test_getFieldContents(t *testing.T) {
	var testString = "test"
	var testInt = 42

	type args struct {
		v any
		k string
		w *multipart.Writer
	}
	tests := []struct {
		name    string
		args    args
		want    string
		wantErr bool
	}{
		{
			name: "regular string",
			args: args{
				v: testString,
			},
			want:    testString,
			wantErr: false,
		}, {
			name: "string pointer",
			args: args{
				v: &testString,
			},
			want:    testString,
			wantErr: false,
		}, {
			name: "integer",
			args: args{
				v: testInt,
			},
			want:    strconv.Itoa(testInt),
			wantErr: false,
		}, {
			name: "integer pointer",
			args: args{
				v: &testInt,
			},
			want:    strconv.Itoa(testInt),
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := getFieldContents(tt.args.v, tt.args.k, tt.args.w)
			if (err != nil) != tt.wantErr {
				t.Errorf("getFieldContents() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("getFieldContents() got = %v, want %v", got, tt.want)
			}
		})
	}
}

type countingReader struct {
	r         io.ReadSeeker
	bytesRead int64
}

func (c *countingReader) Read(p []byte) (n int, err error) {
	n, err = c.r.Read(p)
	c.bytesRead += int64(n)
	return
}

func (c *countingReader) Seek(offset int64, whence int) (int64, error) {
	return c.r.Seek(offset, whence)
}

func TestFileNotBufferedIntoMemory(t *testing.T) {
	fileContents := []byte("hello, this is some file content")

	cr := &countingReader{r: bytes.NewReader(fileContents)}

	// Wire up a FileReader with the counting reader as Data.
	// Intentionally NOT an io.Seeker - we want to catch greedy reads.
	params := map[string]any{
		"document": &FileReader{
			Name: "test.txt",
			Data: cr,
		},
	}

	r, _ := buildMultipart(context.Background(), params)

	// Before draining: file should not have been read yet (streaming, not buffered).
	if cr.bytesRead != 0 {
		t.Errorf("file was read during multipart construction: %d bytes read, expected 0", cr.bytesRead)
	}

	// Drain the multipart body as the HTTP transport would.
	if _, err := io.Copy(io.Discard, r); err != nil {
		t.Fatalf("unexpected error reading multipart body: %v", err)
	}

	// Which means that we should now have read the file.
	if cr.bytesRead != int64(len(fileContents)) {
		t.Errorf("file was read %d bytes after drain, expected exactly %d", cr.bytesRead, len(fileContents))
	}
}

// We want to make sure that retriable requests can in fact be retried - this simulates the HTTP2 GOAWAY state.
func TestGetBodyReturnsCorrectRetryReader(t *testing.T) {
	fileContents := []byte("hello, this is some file content")
	cr := &countingReader{r: bytes.NewReader(fileContents)}

	params := map[string]any{
		"document": &FileReader{
			Name: "test.txt",
			Data: cr,
		},
	}

	req, err := (&BaseBotClient{}).buildRequest(context.Background(), params, "test-token", "sendDocument", nil)
	if err != nil {
		t.Fatalf("unexpected error building request: %v", err)
	}

	if req.GetBody == nil {
		t.Fatal("GetBody should be set for seekable files")
	}

	// Read the request body, simulating our "first request" hitting an HTTP2 GOAWAY
	// GOAWAY would discard the body, but we store it to check equality.
	originalBody, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatalf("failed to read original body: %v", err)
	}
	origContentType := req.Header.Get("Content-Type")

	// We should now have read the file once
	if cr.bytesRead != int64(len(fileContents)) {
		t.Errorf("expected file to be read exactly once after first attempt, got %d bytes read", cr.bytesRead)
	}

	retryBody, err := req.GetBody()
	if err != nil {
		t.Fatalf("GetBody returned error: %v", err)
	}

	retryBodyBytes, err := io.ReadAll(retryBody)
	if err != nil {
		t.Fatalf("failed to read retry body: %v", err)
	}
	retryContentType := req.Header.Get("Content-Type")

	// Retry - we have now read the file twice
	if cr.bytesRead != int64(len(fileContents))*2 {
		t.Errorf("expected file to be read exactly twice after retry, got %d bytes read", cr.bytesRead)
	}

	originalFile := extractFileFromMultipart(t, origContentType, originalBody, "document")
	if !bytes.Equal(fileContents, originalFile) {
		t.Errorf("local file contents do not match original file")
	}

	retryFile := extractFileFromMultipart(t, retryContentType, retryBodyBytes, "document")
	if !bytes.Equal(originalFile, retryFile) {
		t.Errorf("retry file do not match original file")
	}
}

func extractFileFromMultipart(t *testing.T, contentType string, body []byte, formName string) []byte {
	t.Helper()

	_, mediaParams, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatalf("failed to parse content-type: %v", err)
	}

	mr := multipart.NewReader(bytes.NewReader(body), mediaParams["boundary"])
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("failed to read multipart part: %v", err)
		}

		if part.FormName() == formName {
			contents, err := io.ReadAll(part)
			if err != nil {
				t.Fatalf("failed to read file part: %v", err)
			}
			return contents
		}
	}
	t.Fatalf("%s part not found in multipart body", formName)
	return nil
}

func TestBuildMultipartContextHandling(t *testing.T) {
	params := map[string]any{
		"chat_id": "123",
		"text":    "hello",
	}

	t.Run("body is readable with active context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		r, _ := buildMultipart(ctx, params)
		_, err := io.ReadAll(r)
		if err != nil {
			t.Fatalf("expected clean read, got: %v", err)
		}
	})

	t.Run("body read fails after context cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())

		r, _ := buildMultipart(ctx, params)
		cancel()
		time.Sleep(10 * time.Millisecond)

		_, err := io.ReadAll(r)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got: %v", err)
		}
	})

	t.Run("body read fails after context deadline exceeded", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()

		r, _ := buildMultipart(ctx, params)
		time.Sleep(20 * time.Millisecond)

		_, err := io.ReadAll(r)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got: %v", err)
		}
	})

	t.Run("mid-read fails after context cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())

		r, _ := buildMultipart(ctx, params)

		buf := make([]byte, 4)
		if _, err := r.Read(buf); err != nil {
			t.Fatalf("unexpected error on first read: %v", err)
		}

		cancel()
		time.Sleep(10 * time.Millisecond)

		_, err := io.ReadAll(r)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled after mid-read cancel, got: %v", err)
		}
	})
}

func TestRequestWithContext_NilParamsWithOverrides(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer ts.Close()

	bot := &BaseBotClient{
		Client: *ts.Client(),
	}
	opts := &RequestOpts{
		APIURL:         ts.URL,
		OverrideParams: map[string]any{"extra": "value"},
	}

	res, err := bot.RequestWithContext(context.Background(), "token", "getMe", nil, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(res) != "true" {
		t.Errorf("got %s, want true", string(res))
	}
}

// Regression test for https://github.com/PaulSonOfLars/gotgbot/issues/310: files nested inside rich message blocks
// (including blocks nested in other blocks, and the html/markdown media list) must be uploaded and referenced.
func TestRichMessageNestedFilesAttached(t *testing.T) {
	params := map[string]any{
		"rich_message": InputRichMessage{
			Blocks: []InputRichBlock{
				InputRichBlockPhoto{Photo: InputMediaPhoto{Media: InputFileByReader("top.png", bytes.NewReader([]byte("top")))}},
				InputRichBlockCollage{Blocks: []InputRichBlock{
					InputRichBlockPhoto{Photo: InputMediaPhoto{Media: InputFileByReader("nested.png", bytes.NewReader([]byte("nested")))}},
				}},
			},
			Media: []InputRichMessageMedia{
				{Id: "1", Media: InputMediaDocument{Media: InputFileByReader("doc.txt", bytes.NewReader([]byte("doc")))}},
			},
		},
	}

	r, contentType := buildMultipart(context.Background(), params)
	body, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("failed to read multipart body: %v", err)
	}

	for formName, want := range map[string]string{
		"rich_message_0":       "top",
		"rich_message_1_0":     "nested",
		"rich_message-media_0": "doc",
	} {
		if got := extractFileFromMultipart(t, contentType, body, formName); string(got) != want {
			t.Errorf("unexpected contents for %s: got %q, want %q", formName, got, want)
		}
	}

	richMessageJSON := extractFileFromMultipart(t, contentType, body, "rich_message")
	for _, ref := range []string{"attach://rich_message_0", "attach://rich_message_1_0", "attach://rich_message-media_0"} {
		if !bytes.Contains(richMessageJSON, []byte(ref)) {
			t.Errorf("rich_message JSON does not reference %s: %s", ref, richMessageJSON)
		}
	}
}

// Regression test for fields which are documented as strings, but accept "attach://" uploads (eg profile photos,
// story contents, video covers). These must be uploaded and referenced, like any other InputFile.
func TestStringTypedFileFieldsAttached(t *testing.T) {
	params := map[string]any{
		"photo":   InputProfilePhotoStatic{Photo: InputFileByReader("me.jpg", bytes.NewReader([]byte("profile")))},
		"content": InputStoryContentVideo{Video: InputFileByReader("story.mp4", bytes.NewReader([]byte("story")))},
		"media": InputMedias{InputMediaVideo{
			Media: InputFileByReader("video.mp4", bytes.NewReader([]byte("video"))),
			Cover: InputFileByReader("cover.jpg", bytes.NewReader([]byte("cover"))),
		}},
	}

	r, contentType := buildMultipart(context.Background(), params)
	body, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("failed to read multipart body: %v", err)
	}

	for formName, want := range map[string]string{
		"photo":         "profile",
		"content":       "story",
		"media_0":       "video",
		"media_0-cover": "cover",
	} {
		if got := extractFileFromMultipart(t, contentType, body, formName); string(got) != want {
			t.Errorf("unexpected contents for %s: got %q, want %q", formName, got, want)
		}
	}

	if !bytes.Contains(body, []byte(`"cover":"attach://media_0-cover"`)) {
		t.Errorf("media JSON does not reference the uploaded cover: %s", body)
	}
}
