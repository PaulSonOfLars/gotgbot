package ext

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/PaulSonOfLars/gotgbot/v2"
)

// botData Keeps track of the necessary update channels for each gotgbot.Bot.
type botData struct {
	// bot represents the bot for which this data is relevant.
	bot *gotgbot.Bot

	// updateChan represents the incoming updates channel.
	updateChan chan json.RawMessage
	// writers tracks the goroutines writing to updateChan. Shared by pointer across botData copies.
	writers *updateWriters

	// isWebhook distinguishes webhook bots (including root path "/") from polling bots.
	isWebhook bool
	// urlPath defines the incoming webhook URL path for this bot.
	urlPath string
	// webhookSecret stores the webhook secret for this bot.
	webhookSecret string
}

// updateWriters tracks the goroutines writing to updateChan, so that it can be closed safely.
// Writers must acquire() before sending, and release() when done.
type updateWriters struct {
	// mu ensures no writer can register once closeAndWait has cancelled ctx.
	mu sync.RWMutex
	// ctx is cancelled when the bot stops.
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func newUpdateWriters() *updateWriters {
	ctx, cancel := context.WithCancel(context.Background())
	return &updateWriters{ctx: ctx, cancel: cancel}
}

// acquire registers a writer, returning false if the bot is stopping.
func (w *updateWriters) acquire() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.ctx.Err() != nil {
		return false
	}
	w.wg.Add(1)
	return true
}

func (w *updateWriters) release() {
	w.wg.Done()
}

// closeAndWait blocks new writers, and waits for existing ones to finish.
func (w *updateWriters) closeAndWait() {
	w.mu.Lock()
	w.cancel()
	w.mu.Unlock()

	w.wg.Wait()
}

// botMapping Ensures that all botData is stored in a thread-safe manner.
type botMapping struct {
	// mapping keeps track of the data required for each bot. The key is the bot token.
	mapping map[string]botData
	// mux attempts to keep the botMapping data concurrency-safe.
	mux sync.RWMutex
	// urlMapping allows us to keep track of the webhook urls that are in use.
	urlMapping map[string]string
}

var (
	ErrBotAlreadyExists        = errors.New("bot already exists in bot mapping")
	ErrBotUrlPathAlreadyExists = errors.New("url path already exists in bot mapping")
)

func (m *botMapping) addWebhookBot(b *gotgbot.Bot, urlPath string, webhookSecret string) (*botData, error) {
	return m.addBot(b, true, urlPath, webhookSecret)
}

func (m *botMapping) addPollingBot(b *gotgbot.Bot) (*botData, error) {
	return m.addBot(b, false, "", "")
}

// addBot Adds a new bot to the botMapping structure.
// Pass isWebhook=false and empty urlPath/webhookSecret if using polling instead of webhooks.
func (m *botMapping) addBot(b *gotgbot.Bot, isWebhook bool, urlPath string, webhookSecret string) (*botData, error) {
	// Clean up the URLPath such that it remains consistent.
	urlPath = strings.TrimPrefix(urlPath, "/")

	m.mux.Lock()
	defer m.mux.Unlock()

	if m.mapping == nil {
		m.mapping = make(map[string]botData)
	}
	if m.urlMapping == nil {
		m.urlMapping = make(map[string]string)
	}

	if _, ok := m.mapping[b.Token]; ok {
		return nil, ErrBotAlreadyExists
	}

	if isWebhook {
		if _, ok := m.urlMapping[urlPath]; ok {
			return nil, ErrBotUrlPathAlreadyExists
		}
	}

	bData := botData{
		bot:           b,
		updateChan:    make(chan json.RawMessage),
		writers:       newUpdateWriters(),
		isWebhook:     isWebhook,
		urlPath:       urlPath,
		webhookSecret: webhookSecret,
	}

	m.mapping[bData.bot.Token] = bData
	if bData.isWebhook {
		m.urlMapping[bData.urlPath] = bData.bot.Token
	}
	return &bData, nil
}

func (m *botMapping) removeBot(token string) (botData, bool) {
	m.mux.Lock()
	defer m.mux.Unlock()

	bData, ok := m.mapping[token]
	if !ok {
		return botData{}, false
	}

	delete(m.mapping, token)
	if bData.isWebhook {
		delete(m.urlMapping, bData.urlPath)
	}
	return bData, true
}

func (m *botMapping) removeAllBots() []botData {
	m.mux.Lock()
	defer m.mux.Unlock()

	bots := make([]botData, 0, len(m.mapping))
	for key, bData := range m.mapping {
		bots = append(bots, bData)
		delete(m.mapping, key)
		if bData.isWebhook {
			delete(m.urlMapping, bData.urlPath)
		}
	}
	return bots
}

func (m *botMapping) getBots() []botData {
	m.mux.RLock()
	defer m.mux.RUnlock()

	bots := make([]botData, 0, len(m.mapping))
	for _, bData := range m.mapping {
		bots = append(bots, bData)
	}
	return bots
}

func (m *botMapping) getBot(token string) (botData, bool) {
	m.mux.RLock()
	defer m.mux.RUnlock()

	bData, ok := m.mapping[token]
	return bData, ok
}

func (m *botMapping) getBotFromURL(urlPath string) (botData, bool) {
	m.mux.RLock()
	defer m.mux.RUnlock()

	token, ok := m.urlMapping[urlPath]
	if !ok {
		return botData{}, ok
	}

	bData, ok := m.mapping[token]
	return bData, ok
}

func (m *botMapping) getHandlerFunc(logger *slog.Logger, errFunc ErrorFunc, prefix string) func(writer http.ResponseWriter, request *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI == "*" {
			if r.ProtoAtLeast(1, 1) {
				w.Header().Set("Connection", "close")
			}
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		b, ok := m.getBotFromURL(strings.TrimPrefix(r.URL.Path, prefix))
		if !ok {
			// If we don't recognise the URL, we return a 404.
			w.WriteHeader(http.StatusNotFound)
			return
		}

		if !b.writers.acquire() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		defer b.writers.release()

		headerSecret := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
		if b.webhookSecret != "" && b.webhookSecret != headerSecret {
			// Drop any updates from invalid secret tokens.
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		bytes, err := io.ReadAll(r.Body)
		if err != nil {
			if errFunc != nil {
				errFunc(err)
			} else {
				logger.Error("Failed to read incoming update contents", "error", err)
			}
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		b.updateChan <- bytes
	}
}

func (b *botData) stop() {
	b.writers.closeAndWait()
	close(b.updateChan)
}
