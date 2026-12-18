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
	"strconv"
	"strings"
	"sync"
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

	req, _, err := (&BaseBotClient{}).buildRequest(context.Background(), params, "test-token", "sendDocument", nil)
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

	req, _, err := (&BaseBotClient{}).buildRequest(context.Background(), params, "test-token", "sendDocument", nil)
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
	var redirectedHit bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/redirected") {
			redirectedHit = true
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
	if err == nil {
		t.Fatal("expected an error, as non-seekable request bodies cannot follow redirects")
	}
	if redirectedHit {
		t.Fatal("redirect should not have been followed with a non-seekable body")
	}
}

// customAttach is an Attach implementation unknown to the library, which cannot report whether it is seekable.
type customAttach struct{}

func (customAttach) Attach(string, *multipart.Writer) error { return nil }

func TestAllFilesSeekable(t *testing.T) {
	seekable := func() InputFile { return InputFileByReader("f", bytes.NewReader([]byte("data"))) }
	nonSeekable := func() InputFile { return InputFileByReader("f", nonSeekableReader{bytes.NewReader([]byte("data"))}) }

	tests := []struct {
		name   string
		params map[string]any
		want   bool
	}{
		{name: "nil params", params: nil, want: true},
		{name: "no files", params: map[string]any{"chat_id": int64(1), "text": "hi"}, want: true},
		{name: "file by url", params: map[string]any{"photo": InputFileByURL("https://example.com/a.png")}, want: true},
		{name: "file by id", params: map[string]any{"photo": InputFileByID("abc")}, want: true},
		{name: "nil interface value", params: map[string]any{"photo": InputFile(nil)}, want: true},
		{name: "unknown attach implementation", params: map[string]any{"custom": customAttach{}}, want: false},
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
			if got := allFilesSeekable(tt.params); got != tt.want {
				t.Errorf("allFilesSeekable() = %v, want %v", got, tt.want)
			}

			req, _, err := (&BaseBotClient{}).buildRequest(context.Background(), tt.params, "token", "method", nil)
			if err != nil {
				t.Fatalf("unexpected error building request: %v", err)
			}
			if (req.GetBody != nil) != tt.want {
				t.Errorf("GetBody set = %v, want %v", req.GetBody != nil, tt.want)
			}
		})
	}
}

// blockingSeeker is a seekable reader whose first Read blocks until released, simulating a slow file read which is
// still in progress when a request gets retried.
type blockingSeeker struct {
	r        *bytes.Reader
	started  chan struct{}
	release  chan struct{}
	inRead   atomic.Bool
	overlaps atomic.Int32
	once     sync.Once
}

func newBlockingSeeker(data []byte) *blockingSeeker {
	return &blockingSeeker{
		r:       bytes.NewReader(data),
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (b *blockingSeeker) Read(p []byte) (int, error) {
	if b.inRead.Swap(true) {
		b.overlaps.Add(1)
	}
	defer b.inRead.Store(false)

	b.once.Do(func() {
		close(b.started)
		<-b.release
	})
	return b.r.Read(p)
}

func (b *blockingSeeker) Seek(offset int64, whence int) (int64, error) {
	if b.inRead.Load() {
		b.overlaps.Add(1)
	}
	return b.r.Seek(offset, whence)
}

// Regression test: GetBody must not rebuild the body while the previous body is still reading the input files, as
// both bodies would read (and seek) the same reader concurrently, corrupting the upload.
func TestGetBodyWaitsForPreviousBody(t *testing.T) {
	fileContents := []byte("hello, this is some file content")
	file := newBlockingSeeker(fileContents)
	params := map[string]any{"document": InputFileByReader("test.txt", file)}

	req, _, err := (&BaseBotClient{}).buildRequest(context.Background(), params, "token", "sendDocument", nil)
	if err != nil {
		t.Fatalf("unexpected error building request: %v", err)
	}

	// Start reading the original body, until the file read is in progress.
	go func() { _, _ = io.Copy(io.Discard, req.Body) }()
	<-file.started

	// Release the original read after GetBody has been called.
	go func() {
		time.Sleep(20 * time.Millisecond)
		close(file.release)
	}()

	retryBody, err := req.GetBody()
	if err != nil {
		t.Fatalf("GetBody returned error: %v", err)
	}
	if file.inRead.Load() {
		t.Fatal("GetBody returned while the previous body was still reading the file")
	}

	retryBodyBytes, err := io.ReadAll(retryBody)
	if err != nil {
		t.Fatalf("failed to read retry body: %v", err)
	}
	if got := extractFileFromMultipart(t, req.Header.Get("Content-Type"), retryBodyBytes, "document"); !bytes.Equal(got, fileContents) {
		t.Errorf("retry file contents mismatch: got %q, want %q", got, fileContents)
	}
	if n := file.overlaps.Load(); n != 0 {
		t.Errorf("file was accessed concurrently %d times", n)
	}
}

// Regression test: if the previous body is stuck reading a file, GetBody must still respect the request context.
func TestGetBodyRespectsContextWhileWaiting(t *testing.T) {
	file := newBlockingSeeker([]byte("data"))
	defer close(file.release)
	params := map[string]any{"document": InputFileByReader("test.txt", file)}

	ctx, cancel := context.WithCancel(context.Background())
	req, _, err := (&BaseBotClient{}).buildRequest(ctx, params, "token", "sendDocument", nil)
	if err != nil {
		t.Fatalf("unexpected error building request: %v", err)
	}

	go func() { _, _ = io.Copy(io.Discard, req.Body) }()
	<-file.started
	cancel()

	if _, err := req.GetBody(); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from GetBody, got: %v", err)
	}
}

// Regression test: non-seekable files can only be read once. Sending them again must fail, rather than silently
// sending an empty file.
func TestNonSeekableFileReuseFails(t *testing.T) {
	file := InputFileByReader("test.txt", nonSeekableReader{bytes.NewReader([]byte("data"))})

	first, contentType := buildMultipart(context.Background(), map[string]any{"document": file}, randomBoundary())
	firstBytes, err := io.ReadAll(first)
	if err != nil {
		t.Fatalf("unexpected error on first send: %v", err)
	}
	if got := extractFileFromMultipart(t, contentType, firstBytes, "document"); string(got) != "data" {
		t.Fatalf("unexpected first file contents: %q", got)
	}

	second, _ := buildMultipart(context.Background(), map[string]any{"document": file}, randomBoundary())
	if _, err := io.ReadAll(second); !errors.Is(err, ErrFileNotResendable) {
		t.Fatalf("expected an error when resending a non-seekable file, got: %v", err)
	}
}

func TestSeekableFileReuseSucceeds(t *testing.T) {
	file := InputFileByReader("test.txt", bytes.NewReader([]byte("data")))
	for i := 0; i < 2; i++ {
		body, contentType := buildMultipart(context.Background(), map[string]any{"document": file}, randomBoundary())
		bodyBytes, err := io.ReadAll(body)
		if err != nil {
			t.Fatalf("unexpected error on send %d: %v", i, err)
		}
		if got := extractFileFromMultipart(t, contentType, bodyBytes, "document"); string(got) != "data" {
			t.Fatalf("unexpected file contents on send %d: %q", i, got)
		}
	}
}

// Regression test: a nil *FileReader must return an error, rather than panicking in the body writer goroutine (which
// would crash the whole program).
func TestNilFileReaderReturnsError(t *testing.T) {
	tests := map[string]map[string]any{
		"top-level": {"document": (*FileReader)(nil)},
		"nested":    {"media": InputMedias{InputMediaPhoto{Media: (*FileReader)(nil)}}},
	}
	for name, params := range tests {
		t.Run(name, func(t *testing.T) {
			body, _ := buildMultipart(context.Background(), params, randomBoundary())
			if _, err := io.ReadAll(body); !errors.Is(err, ErrNilFileReader) {
				t.Fatalf("expected nil FileReader error, got: %v", err)
			}
		})
	}
}

// Regression test: a request must not return while still reading the input files (e.g. after a timeout), otherwise
// the caller may reuse (e.g. retry) or close the files while we are still reading them.
func TestRequestWaitsForFileReadsBeforeReturning(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer ts.Close()

	file := newBlockingSeeker([]byte("data"))
	var released atomic.Bool
	go func() {
		<-file.started
		// Only release the file read well after the request has timed out.
		time.Sleep(100 * time.Millisecond)
		released.Store(true)
		close(file.release)
	}()

	bot := &BaseBotClient{Client: *ts.Client()}
	params := map[string]any{"document": InputFileByReader("test.txt", file)}
	_, err := bot.RequestWithContext(context.Background(), "token", "sendDocument", params, &RequestOpts{APIURL: ts.URL, Timeout: 20 * time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected the request to time out, got: %v", err)
	}
	if !released.Load() || file.inRead.Load() {
		t.Fatal("request returned while still reading the input file")
	}
}
