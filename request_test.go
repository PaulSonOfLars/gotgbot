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

	boundary, _ := newMultipartBoundary()
	r := buildMultipartWithBoundary(context.Background(), params, boundary)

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

		boundary, _ := newMultipartBoundary()
		r := buildMultipartWithBoundary(ctx, params, boundary)
		_, err := io.ReadAll(r)
		if err != nil {
			t.Fatalf("expected clean read, got: %v", err)
		}
	})

	t.Run("body read fails after context cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())

		boundary, _ := newMultipartBoundary()
		r := buildMultipartWithBoundary(ctx, params, boundary)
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

		boundary, _ := newMultipartBoundary()
		r := buildMultipartWithBoundary(ctx, params, boundary)
		time.Sleep(20 * time.Millisecond)

		_, err := io.ReadAll(r)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got: %v", err)
		}
	})

	t.Run("mid-read fails after context cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())

		boundary, _ := newMultipartBoundary()
		r := buildMultipartWithBoundary(ctx, params, boundary)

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

	boundary, contentType := newMultipartBoundary()
	r := buildMultipartWithBoundary(context.Background(), params, boundary)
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

// nonSeekableReader is an io.Reader which can't be rewound, such as a network stream or a pipe.
type nonSeekableReader struct{ io.Reader }

// Regression test: replaying a request containing nested non-seekable files must fail, rather than silently sending
// empty files.
func TestGetBodyNestedNonSeekableFilesFail(t *testing.T) {
	params := map[string]any{
		"media": InputMedias{InputMediaPhoto{Media: InputFileByReader("photo.jpg", nonSeekableReader{bytes.NewReader([]byte("photo"))})}},
	}

	req, err := (&BaseBotClient{}).buildRequest(context.Background(), params, "test-token", "sendMediaGroup", nil)
	if err != nil {
		t.Fatalf("unexpected error building request: %v", err)
	}

	contentType := req.Header.Get("Content-Type")
	originalBody, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatalf("failed to read original body: %v", err)
	}
	if got := extractFileFromMultipart(t, contentType, originalBody, "media_0"); string(got) != "photo" {
		t.Errorf("unexpected original file contents: %q", got)
	}

	retryBody, err := req.GetBody()
	if err != nil {
		t.Fatalf("GetBody returned error: %v", err)
	}
	if _, err := io.ReadAll(retryBody); !errors.Is(err, ErrFileAlreadyRead) {
		t.Errorf("expected retry body to fail with ErrFileAlreadyRead, got %v", err)
	}
}

// Regression test: retried requests must re-send nested files in full, and must not modify the request headers.
func TestGetBodyNestedFilesRetried(t *testing.T) {
	fileContents := bytes.Repeat([]byte("0123456789"), 100_000) // Large enough that the first body is mid-write.
	params := map[string]any{
		"media": InputMedias{InputMediaPhoto{Media: InputFileByReader("photo.jpg", bytes.NewReader(fileContents))}},
	}

	req, err := (&BaseBotClient{}).buildRequest(context.Background(), params, "test-token", "sendMediaGroup", nil)
	if err != nil {
		t.Fatalf("unexpected error building request: %v", err)
	}
	if req.GetBody == nil {
		t.Fatal("GetBody should be set for nested seekable files")
	}
	contentType := req.Header.Get("Content-Type")

	// Partially read the first body, as a transport might before the connection fails.
	if _, err := io.ReadFull(req.Body, make([]byte, 1024)); err != nil {
		t.Fatalf("failed to partially read original body: %v", err)
	}

	// Get the retry body while the first one is still being written; this must not race on the shared file reader.
	retryBody, err := req.GetBody()
	if err != nil {
		t.Fatalf("GetBody returned error: %v", err)
	}
	retryBodyBytes, err := io.ReadAll(retryBody)
	if err != nil {
		t.Fatalf("failed to read retry body: %v", err)
	}

	if got := req.Header.Get("Content-Type"); got != contentType {
		t.Errorf("Content-Type header changed by GetBody: got %q, want %q", got, contentType)
	}
	if got := extractFileFromMultipart(t, contentType, retryBodyBytes, "media_0"); !bytes.Equal(got, fileContents) {
		t.Errorf("retried file does not match original: got %d bytes, want %d", len(got), len(fileContents))
	}

	if _, err := io.ReadAll(req.Body); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("expected original body to be closed, got %v", err)
	}
}

// Regression test: redirects (which use GetBody) must not silently upload empty files for nested non-seekable readers.
func TestRedirectWithNestedFiles(t *testing.T) {
	fileContents := []byte("photo contents")

	for name, tc := range map[string]struct {
		reader         io.Reader
		wantDelivered  bool
		wantRequestErr bool
	}{
		"seekable files are resent on redirect": {
			reader:        bytes.NewReader(fileContents),
			wantDelivered: true,
		},
		"non-seekable files fail instead of being resent empty": {
			reader:         nonSeekableReader{bytes.NewReader(fileContents)},
			wantRequestErr: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			var received []byte
			mux := http.NewServeMux()
			mux.HandleFunc("/redirected", func(w http.ResponseWriter, r *http.Request) {
				// Note: no t.Fatal calls here, since this runs outside the test goroutine.
				// Failed bodies are aborted mid-request, so may not contain the file.
				if f, _, err := r.FormFile("media_0"); err == nil {
					received, _ = io.ReadAll(f)
				}
				_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
			})
			mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
			})
			server := httptest.NewServer(mux)
			defer server.Close()

			b := &Bot{Token: "1:token", BotClient: &BaseBotClient{DefaultRequestOpts: &RequestOpts{APIURL: server.URL}}}
			_, err := b.SendMediaGroup(1, []InputMedia{InputMediaPhoto{Media: InputFileByReader("photo.jpg", tc.reader)}}, nil)
			if tc.wantRequestErr {
				if !errors.Is(err, ErrFileAlreadyRead) {
					t.Fatalf("expected request to fail with ErrFileAlreadyRead, got: %v", err)
				}
			} else if err != nil {
				t.Fatalf("unexpected request error: %v", err)
			}

			if tc.wantDelivered && !bytes.Equal(received, fileContents) {
				t.Errorf("redirected request received %q, want %q", received, fileContents)
			}
			if !tc.wantDelivered && received != nil {
				t.Errorf("redirected request should not contain the file, but received %q", received)
			}
		})
	}
}
