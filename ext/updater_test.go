package ext_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"
)

func TestUpdaterThrowsErrorWhenSameWebhookAddedTwice(t *testing.T) {
	b := &gotgbot.Bot{
		Token:     "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{},
	}

	d := ext.NewDispatcher(&ext.DispatcherOpts{})
	u := ext.NewUpdater(d, nil)

	err := u.AddWebhook(b, "test", nil)
	if err != nil {
		t.Errorf("failed to add webhook: %v", err)
		return
	}

	// Adding a second time should throw an error
	err = u.AddWebhook(b, "test", nil)
	if err == nil {
		t.Errorf("should have failed to add the same webhook twice, but didnt")
		return
	}
}

func TestUpdaterSupportsWebhookReAdding(t *testing.T) {
	b := &gotgbot.Bot{
		Token:     "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{},
	}

	d := ext.NewDispatcher(&ext.DispatcherOpts{})
	u := ext.NewUpdater(d, nil)

	err := u.AddWebhook(b, "test", nil)
	if err != nil {
		t.Errorf("failed to add webhook: %v", err)
		return
	}

	ok := u.StopBot(b.Token)
	if !ok {
		t.Errorf("failed to stop bot: %v", err)
		return
	}

	// Should be able to re-add the bot now
	err = u.AddWebhook(b, "test", nil)
	if err != nil {
		t.Errorf("Failed to re-add a previously removed bot: %v", err)
		return
	}
}

// This test is a bit strange, as it tries to test concurrency events. Which means it relies on awkward timing
// situations. To try and mitigate this, we run it multiple times in parallel; hoping this will help catch any issues.
// The idea is that we want to be able to test getUpdates both BEFORE as well as AFTER the bot has been stopped.
// Execution flow is:
// - polling is started
// - getUpdates receives "stop" message. Keeps running on loop with a 1s delay.
// - dispatcher processes stop message; calls updater.stopBot, thus closing channels, removing from bot map, and stopping dispatcher.
// - getUpdates receives message again, 1s later; but updater+dispatcher channels are already closed by then.
// - IF not concurrently safe; we get a panic. Else, works fine!
// - Since updater channels are closed, messages should not be processed.
//
// NOTE: IF THIS FAILS, IT IS NOT A FLAKE! Investigate!
func TestUpdaterPollingConcurrency(t *testing.T) {
	for i := range 5 {
		t.Run(fmt.Sprintf("run_%d", i), func(t *testing.T) {
			concurrentTest(t)
		})
	}
}

func concurrentTest(t *testing.T) {
	// we run it in parallel so that we get all the perks
	t.Parallel()

	delay := time.Second
	server := basicTestServer(t, map[string]*testEndpoint{
		"getUpdates": {
			delay: delay,
			replies: []string{
				`{"ok": true, "result": [{"message": {"text": "stop"}}]}`,
			},
			reply: `{"ok": true, "result": []}`,
		},
		"deleteWebhook": {reply: `{"ok": true, "result": true}`},
	})
	defer server.Close()

	reqOpts := &gotgbot.RequestOpts{
		APIURL:  server.URL,
		Timeout: delay * 2,
	}

	b := &gotgbot.Bot{
		Token:     "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{},
	}

	d := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: 1})
	u := ext.NewUpdater(d, nil)

	wg := sync.WaitGroup{}
	wg.Add(1)

	d.AddHandler(handlers.NewMessage(message.Contains("stop"), func(b *gotgbot.Bot, ctx *ext.Context) error {
		if !u.StopBot(b.Token) {
			t.Errorf("Could not stop bot!")
		}
		// Make sure we mark this method as having run only once.
		// (if run twice, we get a panic)
		wg.Done()
		return nil
	}))

	err := u.StartPolling(b, &ext.PollingOpts{
		GetUpdatesOpts: &gotgbot.GetUpdatesOpts{
			RequestOpts: reqOpts,
		},
	})
	if err != nil {
		t.Errorf("failed to start polling: %v", err)
		return
	}

	wg.Wait()
	time.Sleep(delay * 2)
}

func TestUpdater_StopBot(t *testing.T) {
	server := basicTestServer(t, map[string]*testEndpoint{
		"getUpdates": {
			delay: time.Second * 3, // server close will take 3s
			reply: `{"ok": true, "result": []}`,
		},
	})
	defer server.Close()

	reqOpts := &gotgbot.RequestOpts{
		APIURL:  server.URL,
		Timeout: time.Second * 4,
	}

	b := &gotgbot.Bot{
		Token:     "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{},
	}

	d := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: 1})
	u := ext.NewUpdater(d, nil)

	err := u.StartPolling(b, &ext.PollingOpts{
		GetUpdatesOpts: &gotgbot.GetUpdatesOpts{
			RequestOpts: reqOpts,
		},
	})
	if err != nil {
		t.Errorf("failed to start polling: %v", err)
		return
	}

	// sleep to ensure polling is fully underway
	time.Sleep(time.Millisecond * 500)

	// Should still have lots of time until timeout, so... kill the bots.
	start := time.Now()
	u.StopAllBots()

	// If it took longer than 1ms then we know something went wrong; ctx should've stopped immediately.
	since := time.Since(start)
	t.Logf("stopping took %dms", since.Milliseconds())
	if since > 5*time.Millisecond {
		t.Errorf("stopping all bots took %dms; shouldve taken less than 1ms", since.Milliseconds())
	}
}

func TestUpdaterDisallowsEmptyWebhooks(t *testing.T) {
	b := &gotgbot.Bot{
		Token:     "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{},
	}

	d := ext.NewDispatcher(&ext.DispatcherOpts{})
	u := ext.NewUpdater(d, nil)

	err := u.AddWebhook(b, "", nil)
	if !errors.Is(err, ext.ErrEmptyPath) {
		t.Errorf("Expected an empty path error trying to add an empty webhook : %v", err)
		return
	}
}

func TestUpdater_GetHandlerFunc(t *testing.T) {
	b := &gotgbot.Bot{
		Token:     "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{},
	}

	type args struct {
		urlPath       string
		opts          *ext.AddWebhookOpts
		httpResponse  int
		handlerPrefix string
		requestPath   string // Should start with '/'
		headers       map[string]string
	}
	tests := []struct {
		name string
		args args
	}{
		{
			name: "root slash path",
			args: args{
				urlPath:       "/",
				httpResponse:  http.StatusOK,
				handlerPrefix: "/",
				requestPath:   "/",
			},
		}, {
			name: "simple path",
			args: args{
				urlPath:       "123:hello",
				httpResponse:  http.StatusOK,
				handlerPrefix: "/",
				requestPath:   "/123:hello",
			},
		}, {
			name: "slash prefixed path",
			args: args{
				urlPath:       "/123:hello",
				httpResponse:  http.StatusOK,
				handlerPrefix: "/",
				requestPath:   "/123:hello",
			},
		}, {
			name: "using subpath",
			args: args{
				urlPath:       "123:hello",
				httpResponse:  http.StatusOK,
				handlerPrefix: "/test/",
				requestPath:   "/test/123:hello",
			},
		}, {
			name: "unknown path",
			args: args{
				urlPath:       "123:hello",
				httpResponse:  http.StatusNotFound,
				handlerPrefix: "/",
				requestPath:   "/this-path-doesnt-exist",
			},
		}, {
			name: "missing secret token",
			args: args{
				urlPath: "123:hello",
				opts: &ext.AddWebhookOpts{
					SecretToken: "secret",
				},
				httpResponse:  http.StatusUnauthorized,
				handlerPrefix: "/",
				requestPath:   "/123:hello",
			},
		}, {
			name: "matching secret token",
			args: args{
				urlPath: "123:hello",
				opts: &ext.AddWebhookOpts{
					SecretToken: "secret",
				},
				httpResponse:  http.StatusOK,
				handlerPrefix: "/",
				requestPath:   "/123:hello",
				headers: map[string]string{
					"X-Telegram-Bot-Api-Secret-Token": "secret",
				},
			},
		}, {
			name: "invalid secret token",
			args: args{
				urlPath: "123:hello",
				opts: &ext.AddWebhookOpts{
					SecretToken: "secret",
				},
				httpResponse:  http.StatusUnauthorized,
				handlerPrefix: "/",
				requestPath:   "/123:hello",
				headers: map[string]string{
					"X-Telegram-Bot-Api-Secret-Token": "wrong",
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := ext.NewDispatcher(nil)
			u := ext.NewUpdater(d, nil)

			if err := u.AddWebhook(b, tt.args.urlPath, tt.args.opts); err != nil {
				t.Errorf("failed to add webhook: %v", err)
				return
			}

			s := httptest.NewServer(u.GetHandlerFunc(tt.args.handlerPrefix))
			url := s.URL + tt.args.requestPath
			// We pass {} to satisfy JSON handling
			req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url, strings.NewReader("{}"))
			if err != nil {
				t.Errorf("Failed to build request, should have worked: %v", err.Error())
				return
			}

			for k, v := range tt.args.headers {
				req.Header.Set(k, v)
			}

			r, err := s.Client().Do(req)
			if err != nil {
				t.Fatal()
			}

			defer r.Body.Close()
			if r.StatusCode != tt.args.httpResponse {
				t.Errorf("Expected code %d, got %d", tt.args.httpResponse, r.StatusCode)
				return
			}
		})
	}
}

func TestUpdaterAllowsWebhookDeletion(t *testing.T) {
	server := basicTestServer(t, map[string]*testEndpoint{
		"getUpdates":    {reply: `{"ok": true}`},
		"deleteWebhook": {reply: `{"ok": true, "result": true}`},
	})
	defer server.Close()

	reqOpts := &gotgbot.RequestOpts{
		APIURL: server.URL,
	}

	b := &gotgbot.Bot{
		Token: "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{
			DefaultRequestOpts: reqOpts,
		},
	}

	d := ext.NewDispatcher(&ext.DispatcherOpts{})
	u := ext.NewUpdater(d, nil)

	err := u.StartPolling(b, &ext.PollingOpts{
		EnableWebhookDeletion: true,
		GetUpdatesOpts: &gotgbot.GetUpdatesOpts{
			RequestOpts: reqOpts,
		},
	})
	if err != nil {
		t.Errorf("failed to start long poll on first bot: %v", err)
		return
	}

	err = u.Stop()
	if err != nil {
		t.Errorf("failed to stop updater: %v", err)
		return
	}
}

func TestUpdaterSupportsTwoPollingBots(t *testing.T) {
	server := basicTestServer(t, map[string]*testEndpoint{
		"getUpdates": {reply: `{"ok": true, "result": []}`},
	})
	defer server.Close()

	reqOpts := &gotgbot.RequestOpts{
		APIURL: server.URL,
	}

	b1 := &gotgbot.Bot{
		Token: "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{
			DefaultRequestOpts: reqOpts,
		},
	}
	b2 := &gotgbot.Bot{
		Token: "SOME_OTHER_TOKEN",
		BotClient: &gotgbot.BaseBotClient{
			DefaultRequestOpts: reqOpts,
		},
	}

	d := ext.NewDispatcher(&ext.DispatcherOpts{})
	u := ext.NewUpdater(d, nil)

	err := u.StartPolling(b1, &ext.PollingOpts{
		GetUpdatesOpts: &gotgbot.GetUpdatesOpts{
			RequestOpts: reqOpts,
		},
	})
	if err != nil {
		t.Errorf("failed to start long poll on first bot: %v", err)
		return
	}

	// Adding a second time should throw an error
	err = u.StartPolling(b2, &ext.PollingOpts{
		GetUpdatesOpts: &gotgbot.GetUpdatesOpts{
			RequestOpts: reqOpts,
		},
	})
	if err != nil {
		t.Errorf("should be able to add two different polling bots")
		return
	}

	err = u.Stop()
	if err != nil {
		t.Errorf("failed to stop updater: %v", err)
		return
	}
}

func TestUpdaterThrowsErrorWhenSameLongPollAddedTwice(t *testing.T) {
	server := basicTestServer(t, map[string]*testEndpoint{
		"getUpdates": {reply: `{"ok": true, "result": []}`},
	})
	defer server.Close()

	reqOpts := &gotgbot.RequestOpts{
		APIURL: server.URL,
	}

	b := &gotgbot.Bot{
		Token: "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{
			DefaultRequestOpts: reqOpts,
		},
	}

	d := ext.NewDispatcher(&ext.DispatcherOpts{})
	u := ext.NewUpdater(d, nil)

	err := u.StartPolling(b, &ext.PollingOpts{
		GetUpdatesOpts: &gotgbot.GetUpdatesOpts{
			RequestOpts: reqOpts,
		},
	})
	if err != nil {
		t.Errorf("failed to start long poll: %v", err)
		return
	}

	// Adding a second time should throw an error
	err = u.StartPolling(b, &ext.PollingOpts{
		GetUpdatesOpts: &gotgbot.GetUpdatesOpts{
			RequestOpts: reqOpts,
		},
	})
	if err == nil {
		t.Errorf("should have failed to start the same long poll twice, but didnt")
		return
	}

	err = u.Stop()
	if err != nil {
		t.Errorf("failed to stop updater: %v", err)
		return
	}
}

func TestUpdaterSupportsLongPollReAdding(t *testing.T) {
	server := basicTestServer(t, map[string]*testEndpoint{
		"getUpdates": {reply: `{"ok": true, "result": []}`},
	})
	defer server.Close()

	reqOpts := &gotgbot.RequestOpts{
		APIURL: server.URL,
	}

	b := &gotgbot.Bot{
		Token: "SOME_TOKEN",
		BotClient: &gotgbot.BaseBotClient{
			DefaultRequestOpts: reqOpts,
		},
	}

	d := ext.NewDispatcher(&ext.DispatcherOpts{})
	u := ext.NewUpdater(d, nil)

	err := u.StartPolling(b, &ext.PollingOpts{
		GetUpdatesOpts: &gotgbot.GetUpdatesOpts{RequestOpts: reqOpts},
	})
	if err != nil {
		t.Errorf("failed to start longpoll: %v", err)
		return
	}

	ok := u.StopBot(b.Token)
	if !ok {
		t.Errorf("failed to stop bot: %v", err)
		return
	}

	// Should be able to re-add the bot now
	err = u.StartPolling(b, &ext.PollingOpts{
		GetUpdatesOpts: &gotgbot.GetUpdatesOpts{RequestOpts: reqOpts},
	})
	if err != nil {
		t.Errorf("Failed to re-start a previously removed bot: %v", err)
		return
	}

	err = u.Stop()
	if err != nil {
		t.Errorf("failed to stop updater: %v", err)
		return
	}
}

type testEndpoint struct {
	delay time.Duration
	// Will reply these until we run out of replies, at which point we repeat "reply"
	replies []string
	idx     atomic.Int32
	// default reply
	reply string
}

func basicTestServer(t *testing.T, methods map[string]*testEndpoint) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pathItems := strings.Split(r.URL.Path, "/")
		lastItem := pathItems[len(pathItems)-1]
		t.Logf("Received API call to '%s'", lastItem)

		out, ok := methods[lastItem]
		if ok {
			if out.delay != 0 {
				time.Sleep(out.delay)
			}
			count := int(out.idx.Add(1) - 1)
			if len(out.replies) != 0 && len(out.replies) > count {
				fmt.Fprint(w, out.replies[count])
			} else {
				fmt.Fprint(w, out.reply)
			}
			return
		}

		t.Errorf("Unknown API endpoint: '%s'", lastItem)
		bs, err := json.Marshal(gotgbot.Response{
			Ok:          false,
			ErrorCode:   400,
			Description: "unknown test method: " + r.URL.Path,
		})
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusBadRequest)
		w.Write(bs)
	}))

	return srv
}

func BenchmarkUpdaterMultibots(b *testing.B) {
	// Note: This benchmark skips the JSON marshal/unmarshal steps to get an accurate idea of how well the multibot
	//  features work.
	b.Run("single", func(b *testing.B) {
		benchmarkUpdaterWithNBots(b, 1)
	})
	b.Run("ten", func(b *testing.B) {
		benchmarkUpdaterWithNBots(b, 10)
	})
	b.Run("hundred", func(b *testing.B) {
		benchmarkUpdaterWithNBots(b, 100)
	})
	b.Run("thousand", func(b *testing.B) {
		benchmarkUpdaterWithNBots(b, 1000)
	})
}

func benchmarkUpdaterWithNBots(b *testing.B, numBot int) {
	d := ext.NewDispatcher(nil)
	u := ext.NewUpdater(d, nil)

	wg := sync.WaitGroup{}
	d.AddHandler(ext.DummyHandler{F: func(b *gotgbot.Bot, ctx *ext.Context) error {
		wg.Done()
		return nil
	}})

	for i := range numBot {
		token := strconv.Itoa(i)
		err := u.AddWebhook(&gotgbot.Bot{
			Token:     token,
			BotClient: &gotgbot.BaseBotClient{},
		}, token, nil)
		if err != nil {
			b.Fatalf("failed to add webhook for bot: %s", err.Error())
		}
	}

	for i := 0; i < b.N; i++ {
		wg.Add(1)
		token := strconv.Itoa(i % numBot)

		go func() {
			err := u.InjectUpdate(token, gotgbot.Update{Message: &gotgbot.Message{Text: "test"}})
			if err != nil {
				b.Error("failed to send manual update: %w", err)
				b.Fail()
			}
		}()
	}

	wg.Wait()
	d.Stop()
}

func freeLocalAddr(t *testing.T) string {
	t.Helper()

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to find a free port: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("failed to release port: %v", err)
	}
	return addr
}

func TestUpdaterStartServerTwiceDoesNotLeakListener(t *testing.T) {
	d := ext.NewDispatcher(&ext.DispatcherOpts{})
	u := ext.NewUpdater(d, nil)

	if err := u.StartServer(ext.WebhookOpts{ListenAddr: freeLocalAddr(t)}); err != nil {
		t.Fatalf("failed to start first server: %v", err)
	}
	defer func() {
		if err := u.Stop(); err != nil {
			t.Errorf("failed to stop updater: %v", err)
		}
	}()

	secondAddr := freeLocalAddr(t)
	err := u.StartServer(ext.WebhookOpts{ListenAddr: secondAddr})
	if !errors.Is(err, ext.ErrExpectedEmptyServer) {
		t.Fatalf("expected ErrExpectedEmptyServer, got: %v", err)
	}

	// The rejected call must not leave its listener open.
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", secondAddr)
	if err != nil {
		t.Fatalf("rejected StartServer call left %s bound: %v", secondAddr, err)
	}
	_ = ln.Close()
}

type orderingDispatcher struct {
	running        atomic.Int32
	stopCalls      atomic.Int32
	stopTooEarly   atomic.Bool
	startsReturned atomic.Int32
}

func (d *orderingDispatcher) Start(_ *gotgbot.Bot, updates <-chan json.RawMessage) {
	d.running.Add(1)
	defer d.running.Add(-1)
	for range updates {
	}
	time.Sleep(50 * time.Millisecond)
	d.startsReturned.Add(1)
}

func (d *orderingDispatcher) Stop() {
	d.stopCalls.Add(1)
	if d.running.Load() != 0 {
		d.stopTooEarly.Store(true)
	}
}

func TestUpdaterStopWaitsForDispatcherStartLoops(t *testing.T) {
	d := &orderingDispatcher{}
	u := ext.NewUpdater(d, nil)

	for _, path := range []string{"a", "b"} {
		b := &gotgbot.Bot{Token: "SOME_TOKEN_" + path, BotClient: &gotgbot.BaseBotClient{}}
		if err := u.AddWebhook(b, path, nil); err != nil {
			t.Fatalf("failed to add webhook: %v", err)
		}
	}

	if err := u.Stop(); err != nil {
		t.Fatalf("failed to stop updater: %v", err)
	}
	if d.stopTooEarly.Load() {
		t.Fatal("Dispatcher.Stop was called before all Dispatcher.Start loops returned")
	}
	if got := d.startsReturned.Load(); got != 2 {
		t.Fatalf("expected 2 Start loops to have returned, got %d", got)
	}

	if err := u.Stop(); err != nil {
		t.Fatalf("failed to stop updater a second time: %v", err)
	}
}

func TestUpdaterIdleReturnsAfterStop(t *testing.T) {
	u := ext.NewUpdater(ext.NewDispatcher(nil), nil)

	done := make(chan struct{})
	go func() {
		u.Idle()
		close(done)
	}()

	if err := u.Stop(); err != nil {
		t.Fatalf("failed to stop updater: %v", err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Idle did not return after Stop")
	}

	// Idle after Stop should return immediately.
	u.Idle()
}

type setWebhookRecorder struct {
	gotgbot.BaseBotClient
	mu    sync.Mutex
	calls []string
}

func (c *setWebhookRecorder) RequestWithContext(ctx context.Context, token, method string, params map[string]any, _ *gotgbot.RequestOpts) (json.RawMessage, error) {
	if method == "setWebhook" {
		c.mu.Lock()
		c.calls = append(c.calls, fmt.Sprintf("%s=%v", token, params["url"]))
		c.mu.Unlock()
		return json.RawMessage(`true`), nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestUpdaterSetAllBotWebhooksSkipsPollingBots(t *testing.T) {
	d := ext.NewDispatcher(nil)
	u := ext.NewUpdater(d, nil)

	client := &setWebhookRecorder{}
	if err := u.AddWebhook(&gotgbot.Bot{Token: "111:webhook", BotClient: client}, "/", nil); err != nil {
		t.Fatalf("AddWebhook: %v", err)
	}
	if err := u.StartPolling(&gotgbot.Bot{Token: "222:polling", BotClient: client}, nil); err != nil {
		t.Fatalf("StartPolling: %v", err)
	}
	defer u.StopAllBots()

	if err := u.SetAllBotWebhooks("https://example.com", nil); err != nil {
		t.Fatalf("SetAllBotWebhooks: %v", err)
	}

	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.calls) != 1 || client.calls[0] != "111:webhook=https://example.com/" {
		t.Fatalf("setWebhook calls = %v, want [111:webhook=https://example.com/]", client.calls)
	}
}

type blockingBody struct {
	entered chan struct{}
	release chan struct{}
	payload []byte
	done    bool
}

func (b *blockingBody) Read(p []byte) (int, error) {
	if b.done {
		return 0, io.EOF
	}
	close(b.entered)
	<-b.release
	b.done = true
	return copy(p, b.payload), io.EOF
}

func TestWebhookStopBotWaitsForActiveHandlerWriter(t *testing.T) {
	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := ext.NewDispatcher(&ext.DispatcherOpts{Logger: discardLog})
	u := ext.NewUpdater(d, &ext.UpdaterOpts{Logger: discardLog})

	handled := make(chan struct{})
	d.AddHandler(ext.DummyHandler{F: func(_ *gotgbot.Bot, _ *ext.Context) error {
		close(handled)
		return nil
	}})

	b := &gotgbot.Bot{Token: "123:wh-writer", BotClient: &gotgbot.BaseBotClient{}}
	if err := u.AddWebhook(b, "hook", nil); err != nil {
		t.Fatalf("AddWebhook: %v", err)
	}

	raw, _ := json.Marshal(gotgbot.Update{UpdateId: 1, Message: &gotgbot.Message{Text: "ok"}})
	body := &blockingBody{entered: make(chan struct{}), release: make(chan struct{}), payload: raw}
	reqDone := make(chan struct{})
	go func() {
		defer close(reqDone)
		u.GetHandlerFunc("/")(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/hook", body))
	}()
	<-body.entered

	stopDone := make(chan struct{})
	go func() {
		u.StopBot(b.Token)
		close(stopDone)
	}()
	select {
	case <-stopDone:
		t.Fatal("StopBot returned while webhook handler was still active")
	case <-time.After(30 * time.Millisecond):
	}

	close(body.release)
	<-reqDone
	<-stopDone
	select {
	case <-handled:
	case <-time.After(time.Second):
		t.Fatal("in-flight webhook update was not handled")
	}
}

type noopClient struct{ gotgbot.BaseBotClient }

func (c *noopClient) RequestWithContext(ctx context.Context, _, _ string, _ map[string]any, _ *gotgbot.RequestOpts) (json.RawMessage, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestUpdaterConcurrentStartPollingAndStopBot(t *testing.T) {
	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))
	for iter := range 30 {
		d := ext.NewDispatcher(&ext.DispatcherOpts{Logger: discardLog})
		u := ext.NewUpdater(d, &ext.UpdaterOpts{Logger: discardLog})
		token := fmt.Sprintf("123:poll-%d", iter)
		b := &gotgbot.Bot{Token: token, BotClient: &noopClient{}}

		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _ = u.StartPolling(b, nil) }()
		go func() { defer wg.Done(); u.StopBot(token) }()
		wg.Wait()
		u.StopAllBots()
	}
}
