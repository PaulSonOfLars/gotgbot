package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/widgetquery"
)

type counterState struct {
	Count int `json:"count"`
}

var (
	counterMu     sync.Mutex
	counterValues = map[string]int{}
)

// This bot demonstrates how to use Telegram Bot API 10.4 HTML widgets.
// It sends an interactive counter widget via SendWidget, and handles
// button clicks using WidgetQuery handlers and AnswerWidgetQuery.
func main() {
	token := os.Getenv("TOKEN")
	if token == "" {
		panic("TOKEN environment variable is empty")
	}

	b, err := gotgbot.NewBot(token, nil)
	if err != nil {
		panic("failed to create new bot: " + err.Error())
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{
		Error: func(b *gotgbot.Bot, ctx *ext.Context, err error) ext.DispatcherAction {
			log.Println("an error occurred while handling update:", err.Error())
			return ext.DispatcherActionNoop
		},
		MaxRoutines: ext.DefaultMaxRoutines,
		Logger:      logger,
	})
	updater := ext.NewUpdater(dispatcher, &ext.UpdaterOpts{Logger: logger})

	// /start command to send the counter widget
	dispatcher.AddHandler(handlers.NewCommand("start", sendCounterWidget))

	// Handle widget query button presses
	dispatcher.AddHandler(handlers.NewWidgetQuery(widgetquery.Prefix("counter:"), handleCounterQuery))

	err = updater.StartPolling(b, &ext.PollingOpts{
		DropPendingUpdates: true,
		GetUpdatesOpts: &gotgbot.GetUpdatesOpts{
			Timeout: 9,
			RequestOpts: &gotgbot.RequestOpts{
				Timeout: time.Second * 10,
			},
		},
	})
	if err != nil {
		panic("failed to start polling: " + err.Error())
	}
	logger.Info("Bot has been started...", "bot_username", b.BotFullInfo.Username)

	updater.Idle()
}

//go:embed widget.html
var widgetHTML string

func sendCounterWidget(b *gotgbot.Bot, ctx *ext.Context) error {
	initialData, err := json.Marshal(counterState{Count: 0})
	if err != nil {
		return fmt.Errorf("failed to marshal initial widget data: %w", err)
	}
	_, err = b.SendWidget(ctx.EffectiveChat.Id, widgetHTML, &gotgbot.SendWidgetOpts{
		AllowQueries: true,
		ChatData:     string(initialData),
	})
	return err
}

func handleCounterQuery(b *gotgbot.Bot, ctx *ext.Context) error {
	wq := ctx.WidgetQuery

	key := getWidgetKey(wq)

	counterMu.Lock()
	prev := counterValues[key]
	count := prev
	switch wq.Data {
	case "counter:inc":
		count++
	case "counter:dec":
		count--
	case "counter:reset":
		count = 0
	}
	counterValues[key] = count
	counterMu.Unlock()

	newState := counterState{Count: count}
	raw, err := json.Marshal(newState)
	if err != nil {
		return err
	}

	// EditMessageWidgetData updates the message's stored chat state (chatData). Telegram pushes it
	// to every open copy of this widget in the chat, firing their 'chatDataChanged' event, so other
	// users see the new count too. It does NOT answer the query.
	// Telegram rejects edits that change nothing, so skip it when the count is unchanged (e.g. reset at 0).
	if count != prev {
		if err := persistChatData(b, wq, string(raw)); err != nil {
			return fmt.Errorf("failed to persist widget chat data: %w", err)
		}
	}

	// AnswerWidgetQuery replies to the request; every query must be answered within 15 seconds.
	// The data is delivered only to the widget that sent the request (as the result of its
	// TelegramWidget.request() call), and does NOT change the stored state seen by anyone else.
	_, err = b.AnswerWidgetQuery(wq.Id, &gotgbot.AnswerWidgetQueryOpts{
		Data: string(raw),
	})
	return err
}

func getWidgetKey(wq *gotgbot.WidgetQuery) string {
	if wq.InlineMessageId != "" {
		return "inline:" + wq.InlineMessageId
	}
	if wq.Chat != nil {
		return fmt.Sprintf("msg:%d:%d", wq.Chat.Id, wq.MessageId)
	}
	return "user:" + strconv.FormatInt(wq.From.Id, 10)
}

func persistChatData(b *gotgbot.Bot, wq *gotgbot.WidgetQuery, data string) error {
	opts := &gotgbot.EditMessageWidgetDataOpts{ChatData: data}
	if wq.InlineMessageId != "" {
		opts.InlineMessageId = wq.InlineMessageId
	} else if wq.Chat != nil && wq.MessageId != 0 {
		opts.ChatId = wq.Chat.Id
		opts.MessageId = wq.MessageId
	} else {
		return nil
	}
	_, err := b.EditMessageWidgetData(opts)
	return err
}
