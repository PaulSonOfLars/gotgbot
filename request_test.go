package gotgbot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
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

	r, _ := buildMultipart(context.Background(), params, randomBoundary())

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

		r, _ := buildMultipart(ctx, params, randomBoundary())
		_, err := io.ReadAll(r)
		if err != nil {
			t.Fatalf("expected clean read, got: %v", err)
		}
	})

	t.Run("body read fails after context cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())

		r, _ := buildMultipart(ctx, params, randomBoundary())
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

		r, _ := buildMultipart(ctx, params, randomBoundary())
		time.Sleep(20 * time.Millisecond)

		_, err := io.ReadAll(r)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got: %v", err)
		}
	})

	t.Run("mid-read fails after context cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())

		r, _ := buildMultipart(ctx, params, randomBoundary())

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

	r, contentType := buildMultipart(context.Background(), params, randomBoundary())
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

	r, contentType := buildMultipart(context.Background(), params, randomBoundary())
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

// nonSeekableReader hides any io.Seeker implementation of the underlying reader.
type nonSeekableReader struct {
	io.Reader
}

// Regression test for https://github.com/PaulSonOfLars/gotgbot/issues/322: rebuilt request bodies must use the same
// multipart boundary as the original Content-Type header, and must not modify the request headers.
func TestGetBodyKeepsMultipartBoundary(t *testing.T) {
	fileContents := []byte("hello, this is some file content")
	params := map[string]any{
		"document": InputFileByReader("test.txt", bytes.NewReader(fileContents)),
	}

	req, err := (&BaseBotClient{}).buildRequest(context.Background(), params, "test-token", "sendDocument", nil)
	if err != nil {
		t.Fatalf("unexpected error building request: %v", err)
	}
	if req.GetBody == nil {
		t.Fatal("GetBody should be set for seekable files")
	}

	contentType := req.Header.Get("Content-Type")
	if _, err := io.ReadAll(req.Body); err != nil {
		t.Fatalf("failed to read original body: %v", err)
	}

	// Snapshot the header, as the http.Client does before following redirects.
	headerSnapshot := req.Header.Clone()

	retryBody, err := req.GetBody()
	if err != nil {
		t.Fatalf("GetBody returned error: %v", err)
	}
	retryBodyBytes, err := io.ReadAll(retryBody)
	if err != nil {
		t.Fatalf("failed to read retry body: %v", err)
	}

	if got := req.Header.Get("Content-Type"); got != contentType {
		t.Errorf("GetBody modified the request Content-Type: got %q, want %q", got, contentType)
	}

	// The retry body must be parseable with the snapshotted header.
	retryFile := extractFileFromMultipart(t, headerSnapshot.Get("Content-Type"), retryBodyBytes, "document")
	if !bytes.Equal(retryFile, fileContents) {
		t.Errorf("retry file contents mismatch: got %q, want %q", retryFile, fileContents)
	}
}

// Regression test for https://github.com/PaulSonOfLars/gotgbot/issues/322: file uploads must survive 307/308 redirects.
func TestFileUploadFollowsRedirect(t *testing.T) {
	for _, code := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			fileContents := []byte("fake-image-bytes")
			mediaContents := []byte("fake-media-bytes")

			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/redirected") {
					http.Redirect(w, r, "/redirected", code)
					return
				}

				if err := r.ParseMultipartForm(1 << 20); err != nil {
					fmt.Fprintf(w, `{"ok":false,"error_code":400,"description":%q}`, "multipart parse error: "+err.Error())
					return
				}
				for formName, want := range map[string][]byte{"photo": fileContents, "media_0": mediaContents} {
					f, _, err := r.FormFile(formName)
					if err != nil {
						fmt.Fprintf(w, `{"ok":false,"error_code":400,"description":%q}`, "missing file "+formName+": "+err.Error())
						return
					}
					got, _ := io.ReadAll(f)
					if !bytes.Equal(got, want) {
						fmt.Fprintf(w, `{"ok":false,"error_code":400,"description":%q}`, fmt.Sprintf("bad contents for %s: %q", formName, got))
						return
					}
				}
				w.Write([]byte(`{"ok":true,"result":true}`))
			}))
			defer ts.Close()

			bot := &BaseBotClient{Client: *ts.Client()}
			params := map[string]any{
				"photo": InputFileByReader("photo.jpg", bytes.NewReader(fileContents)),
				"media": InputMedias{InputMediaPhoto{Media: InputFileByReader("media.jpg", bytes.NewReader(mediaContents))}},
			}

			_, err := bot.RequestWithContext(context.Background(), "token", "sendPhoto", params, &RequestOpts{APIURL: ts.URL})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// Regression test for https://github.com/PaulSonOfLars/gotgbot/issues/322: non-seekable files nested within other
// values must not be silently resent as empty files when a request is redirected.
func TestNonSeekableNestedFileNotResentOnRedirect(t *testing.T) {
	var delivered atomic.Bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/redirected") {
			// The resent body fails part way through, so the file should never arrive.
			if _, _, err := r.FormFile("media_0"); err == nil {
				delivered.Store(true)
			}
			w.Write([]byte(`{"ok":true,"result":true}`))
			return
		}
		http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
	}))
	defer ts.Close()

	bot := &BaseBotClient{Client: *ts.Client()}
	params := map[string]any{
		"media": InputMedias{
			InputMediaPhoto{Media: InputFileByReader("photo.jpg", nonSeekableReader{bytes.NewReader([]byte("data"))})},
		},
	}

	_, err := bot.RequestWithContext(context.Background(), "token", "sendMediaGroup", params, &RequestOpts{APIURL: ts.URL})
	if !errors.Is(err, ErrFileAlreadyRead) {
		t.Fatalf("expected ErrFileAlreadyRead, as non-seekable files cannot be resent; got: %v", err)
	}
	if delivered.Load() {
		t.Fatal("redirect should not have resent the non-seekable file")
	}
}

// A non-seekable FileReader reused for a second request must fail, rather than silently sending an empty file.
func TestNonSeekableFileReaderReuse(t *testing.T) {
	file := InputFileByReader("doc.txt", nonSeekableReader{bytes.NewReader([]byte("hello"))})
	for i, wantErr := range []bool{false, true} {
		req, err := (&BaseBotClient{}).buildRequest(context.Background(), map[string]any{"document": file}, "token", "sendDocument", nil)
		if err != nil {
			t.Fatalf("unexpected error building request %d: %v", i, err)
		}
		body, err := io.ReadAll(req.Body)
		if !wantErr {
			if err != nil {
				t.Fatalf("unexpected error reading request %d: %v", i, err)
			}
			if got := extractFileFromMultipart(t, req.Header.Get("Content-Type"), body, "document"); string(got) != "hello" {
				t.Errorf("unexpected file contents for request %d: %q", i, got)
			}
		} else if !errors.Is(err, ErrFileAlreadyRead) {
			t.Errorf("expected request %d to fail with ErrFileAlreadyRead, got: %v", i, err)
		}
	}
}

// An *os.File for a pipe is an io.Seeker which can't seek; it must still be sent once, but never resent.
func TestPipeFileSentOnce(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create pipe: %v", err)
	}
	defer r.Close()
	go func() {
		_, _ = w.Write([]byte("hello"))
		_ = w.Close()
	}()

	params := map[string]any{"document": InputFileByReader("doc.txt", r)}
	req, err := (&BaseBotClient{}).buildRequest(context.Background(), params, "token", "sendDocument", nil)
	if err != nil {
		t.Fatalf("unexpected error building request: %v", err)
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatalf("failed to read original body: %v", err)
	}
	if got := extractFileFromMultipart(t, req.Header.Get("Content-Type"), body, "document"); string(got) != "hello" {
		t.Errorf("unexpected file contents: %q", got)
	}

	retryBody, err := req.GetBody()
	if err != nil {
		t.Fatalf("GetBody returned error: %v", err)
	}
	if _, err := io.ReadAll(retryBody); !errors.Is(err, ErrFileAlreadyRead) {
		t.Errorf("expected retry body to fail with ErrFileAlreadyRead, got: %v", err)
	}
}

// GetBody can be called while the previous body is still being written; the two must never read the same file at
// once (run with -race).
func TestGetBodyWhilePreviousBodyWriting(t *testing.T) {
	fileContents := bytes.Repeat([]byte("0123456789"), 100_000) // Large enough that the first body is mid-write.
	params := map[string]any{
		"media": InputMedias{InputMediaPhoto{Media: InputFileByReader("photo.jpg", bytes.NewReader(fileContents))}},
	}

	req, err := (&BaseBotClient{}).buildRequest(context.Background(), params, "token", "sendMediaGroup", nil)
	if err != nil {
		t.Fatalf("unexpected error building request: %v", err)
	}
	contentType := req.Header.Get("Content-Type")

	// Partially read the first body, as a transport might before the connection fails.
	if _, err := io.ReadFull(req.Body, make([]byte, 1024)); err != nil {
		t.Fatalf("failed to partially read original body: %v", err)
	}

	for range 2 {
		retryBody, err := req.GetBody()
		if err != nil {
			t.Fatalf("GetBody returned error: %v", err)
		}
		retryBodyBytes, err := io.ReadAll(retryBody)
		if err != nil {
			t.Fatalf("failed to read retry body: %v", err)
		}
		if got := extractFileFromMultipart(t, contentType, retryBodyBytes, "media_0"); !bytes.Equal(got, fileContents) {
			t.Errorf("retried file does not match original: got %d bytes, want %d", len(got), len(fileContents))
		}
	}

	if _, err := io.ReadAll(req.Body); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("expected original body to be closed, got: %v", err)
	}
}

// customAttach is an Attach implementation unknown to the library.
type customAttach struct{}

func (customAttach) Attach(string, *multipart.Writer) error { return nil }

// Resent bodies must contain every seekable file, and fail for any non-seekable one, however deeply nested.
func TestGetBodyResendsOnlySeekableFiles(t *testing.T) {
	seekable := func() InputFile { return InputFileByReader("f", bytes.NewReader([]byte("data"))) }
	nonSeekable := func() InputFile { return InputFileByReader("f", nonSeekableReader{bytes.NewReader([]byte("data"))}) }

	tests := []struct {
		name   string
		params map[string]any
		want   bool // whether the body can be resent
	}{
		{name: "nil params", params: nil, want: true},
		{name: "no files", params: map[string]any{"chat_id": int64(1), "text": "hi"}, want: true},
		{name: "file by url", params: map[string]any{"photo": InputFileByURL("https://example.com/a.png")}, want: true},
		{name: "file by id", params: map[string]any{"photo": InputFileByID("abc")}, want: true},
		{name: "nil interface value", params: map[string]any{"photo": InputFile(nil)}, want: true},
		{name: "top-level seekable", params: map[string]any{"photo": seekable()}, want: true},
		{name: "top-level non-seekable", params: map[string]any{"photo": nonSeekable()}, want: false},
		{
			name:   "seekable media in InputMedias",
			params: map[string]any{"media": InputMedias{InputMediaPhoto{Media: seekable()}, InputMediaDocument{Media: seekable(), Thumbnail: seekable()}}},
			want:   true,
		}, {
			name:   "non-seekable media in InputMedias",
			params: map[string]any{"media": InputMedias{InputMediaPhoto{Media: seekable()}, InputMediaPhoto{Media: nonSeekable()}}},
			want:   false,
		}, {
			name:   "non-seekable thumbnail in InputMedias",
			params: map[string]any{"media": InputMedias{InputMediaDocument{Media: seekable(), Thumbnail: nonSeekable()}}},
			want:   false,
		}, {
			name:   "non-seekable single InputMedia",
			params: map[string]any{"media": InputMediaVideo{Media: nonSeekable()}},
			want:   false,
		}, {
			name:   "non-seekable paid media",
			params: map[string]any{"media": InputPaidMedias{InputPaidMediaPhoto{Media: nonSeekable()}}},
			want:   false,
		}, {
			name:   "non-seekable sticker slice",
			params: map[string]any{"stickers": InputStickers{{Sticker: seekable()}, {Sticker: nonSeekable()}}},
			want:   false,
		}, {
			name:   "non-seekable pointer struct",
			params: map[string]any{"sticker": &InputSticker{Sticker: nonSeekable()}},
			want:   false,
		}, {
			name: "deeply nested non-seekable rich message",
			params: map[string]any{"rich_message": InputRichMessage{
				Blocks: []InputRichBlock{
					InputRichBlockCollage{Blocks: []InputRichBlock{
						InputRichBlockPhoto{Photo: InputMediaPhoto{Media: nonSeekable()}},
					}},
				},
			}},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := (&BaseBotClient{}).buildRequest(context.Background(), tt.params, "token", "method", nil)
			if err != nil {
				t.Fatalf("unexpected error building request: %v", err)
			}
			if _, err := io.ReadAll(req.Body); err != nil {
				t.Fatalf("failed to read original body: %v", err)
			}

			retryBody, err := req.GetBody()
			if err != nil {
				t.Fatalf("GetBody returned error: %v", err)
			}
			_, err = io.ReadAll(retryBody)
			if tt.want && err != nil {
				t.Errorf("expected retry body to be resent, got: %v", err)
			}
			if !tt.want && !errors.Is(err, ErrFileAlreadyRead) {
				t.Errorf("expected retry body to fail with ErrFileAlreadyRead, got: %v", err)
			}
		})
	}
}

func BenchmarkRequestHTTP2(b *testing.B) {
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			http.Error(w, "expected HTTP/2", http.StatusBadRequest)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	ts.EnableHTTP2 = true
	ts.StartTLS()
	defer ts.Close()

	bot := &BaseBotClient{Client: *ts.Client(), DefaultRequestOpts: &RequestOpts{APIURL: ts.URL}}
	b.ReportAllocs()
	for b.Loop() {
		params := map[string]any{
			"chat_id":                     int64(-1001234567890),
			"text":                        "Hello there, this is a fairly typical message reply.",
			"reply_parameters":            ReplyParameters{MessageId: 1234},
			"link_preview_options":        LinkPreviewOptions{IsDisabled: true},
			"allow_sending_without_reply": true,
		}
		if _, err := bot.RequestWithContext(context.Background(), "token", "sendMessage", params, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func TestHasFileData(t *testing.T) {
	tests := []struct {
		name   string
		params map[string]any
		want   bool
	}{
		{name: "no params", params: nil, want: false},
		{name: "simple values", params: map[string]any{"chat_id": int64(1), "text": "hi", "reply_parameters": ReplyParameters{MessageId: 1}}, want: false},
		{name: "file by id", params: map[string]any{"photo": InputFileByID("some-file-id")}, want: false},
		{name: "file by url", params: map[string]any{"photo": InputFileByURL("https://example.com/a.png")}, want: false},
		{name: "nil file reader", params: map[string]any{"photo": (*FileReader)(nil)}, want: false},
		{name: "file by reader", params: map[string]any{"photo": InputFileByReader("a.png", bytes.NewReader([]byte("a")))}, want: true},
		{name: "nested attach", params: map[string]any{"media": InputMedias{InputMediaPhoto{Media: InputFileByID("id")}}}, want: true},
		{name: "custom attach", params: map[string]any{"thing": customAttach{}}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasFileData(tt.params); got != tt.want {
				t.Errorf("hasFileData() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildRequestWithoutFilesIsBuffered(t *testing.T) {
	params := map[string]any{"chat_id": int64(123), "text": "hello", "photo": InputFileByID("some-file-id")}

	req, err := (&BaseBotClient{}).buildRequest(context.Background(), params, "test-token", "sendPhoto", nil)
	if err != nil {
		t.Fatalf("unexpected error building request: %v", err)
	}
	if req.ContentLength <= 0 {
		t.Errorf("expected a known content length, got %d", req.ContentLength)
	}
	if req.GetBody == nil {
		t.Fatal("GetBody should be set for buffered requests")
	}

	for _, getBody := range []func() (io.ReadCloser, error){
		func() (io.ReadCloser, error) { return req.Body, nil },
		req.GetBody,
	} {
		body, err := getBody()
		if err != nil {
			t.Fatalf("failed to get body: %v", err)
		}

		r, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "/", body)
		if err != nil {
			t.Fatalf("failed to build parse request: %v", err)
		}
		r.Header.Set("Content-Type", req.Header.Get("Content-Type"))
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("failed to parse body: %v", err)
		}
		for k, want := range map[string]string{"chat_id": "123", "text": "hello", "photo": "some-file-id"} {
			if got := r.FormValue(k); got != want {
				t.Errorf("unexpected value for %s: got %q, want %q", k, got, want)
			}
		}
	}
}

func TestRequestWithoutFilesFollowsRedirect(t *testing.T) {
	for _, code := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/redirected") {
					http.Redirect(w, r, "/redirected", code)
					return
				}
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					fmt.Fprintf(w, `{"ok":false,"error_code":400,"description":%q}`, "multipart parse error: "+err.Error())
					return
				}
				if r.FormValue("chat_id") != "123" || r.FormValue("text") != "hello" {
					fmt.Fprintf(w, `{"ok":false,"error_code":400,"description":%q}`, "unexpected form: "+fmt.Sprint(r.MultipartForm.Value))
					return
				}
				_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
			}))
			defer ts.Close()

			bot := &BaseBotClient{Client: *ts.Client()}
			params := map[string]any{"chat_id": int64(123), "text": "hello"}
			if _, err := bot.RequestWithContext(context.Background(), "token", "sendMessage", params, &RequestOpts{APIURL: ts.URL}); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
