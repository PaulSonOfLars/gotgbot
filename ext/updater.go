package ext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
)

var (
	ErrMissingCertOrKeyFile = errors.New("missing certfile or keyfile")
	ErrExpectedEmptyServer  = errors.New("expected server to be nil")
	ErrNotFound             = errors.New("not found")
	ErrEmptyPath            = errors.New("empty path")
)

type ErrorFunc func(error)

type Updater struct {
	// Dispatcher is where all the incoming updates are sent to be processed.
	// The Dispatcher runs in a separate goroutine, allowing for parallel update processing and dispatching.
	// Once the Updater has received an update, it sends it to the Dispatcher over a JSON channel.
	Dispatcher UpdateDispatcher

	// UnhandledErrFunc provides more flexibility for dealing with previously unhandled errors, such as failures to get
	// updates (when long-polling), or failures to unmarshal.
	// If nil, the error goes to the logger.
	UnhandledErrFunc ErrorFunc
	// Logger specifies an optional logger for unexpected behavior from handlers.
	Logger *slog.Logger

	// idleCtx is cancelled by Stop, which ends Idle.
	idleCtx    context.Context
	stopIdling context.CancelFunc
	// dispatcherLoops tracks running Dispatcher.Start calls.
	dispatcherLoops sync.WaitGroup
	// webhookServer is the server in charge of receiving all incoming webhook updates.
	webhookServer *http.Server

	// botMapping keeps track of the data required for each bot, in a thread-safe manner.
	botMapping botMapping
}

// UpdaterOpts defines various fields that can be changed to configure a new Updater.
type UpdaterOpts struct {
	// UnhandledErrFunc provides more flexibility for dealing with previously unhandled errors, such as failures to get
	// updates (when long-polling), or failures to unmarshal.
	// If nil, the error goes to the logger.
	UnhandledErrFunc ErrorFunc
	// Logger specifies an optional logger for unexpected behavior from handlers.
	Logger *slog.Logger
}

// NewUpdater Creates a new Updater, as well as a Dispatcher and any optional updater configurations (via UpdaterOpts).
func NewUpdater(dispatcher UpdateDispatcher, opts *UpdaterOpts) *Updater {
	var unhandledErrFunc ErrorFunc
	logger := slog.Default()

	if opts != nil {
		logger = iftrue(opts.Logger == nil, logger, opts.Logger)
		unhandledErrFunc = opts.UnhandledErrFunc
	}

	idleCtx, stopIdling := context.WithCancel(context.Background())

	return &Updater{
		Dispatcher:       dispatcher,
		UnhandledErrFunc: unhandledErrFunc,
		Logger:           logger.With("component", "updater"),
		botMapping:       botMapping{},
		idleCtx:          idleCtx,
		stopIdling:       stopIdling,
	}
}

// PollingOpts represents the optional values to start long polling.
type PollingOpts struct {
	// DropPendingUpdates toggles whether to drop updates which were sent before the bot was started.
	// This also implicitly enables webhook deletion.
	DropPendingUpdates bool
	// EnableWebhookDeletion deletes any existing webhooks to ensure that the updater works fine.
	EnableWebhookDeletion bool
	// GetUpdatesOpts represents the opts passed to GetUpdates.
	// Note: It is recommended you edit the values here when running in production environments.
	// Suggestions include:
	//    - Changing the "GetUpdatesOpts.AllowedUpdates" to only refer to updates relevant to your bot's functionality.
	//    - Using a non-0 "GetUpdatesOpts.Timeout" value. This is how "long" telegram will hold the long-polling call
	//    while waiting for new messages. A value of 0 causes telegram to reply immediately, which will then cause
	//    your bot to immediately ask for more updates. While this can seem fine, it will eventually causing
	//    telegram to delay your requests when left running over longer periods. If you are seeing lots
	//    of "context deadline exceeded" errors on GetUpdates, this is likely the cause.
	//    Keep in mind that a timeout of 10 does not mean you only get updates every 10s; by the nature of
	//    long-polling, Telegram responds to your request as soon as new messages are available.
	//    When setting this, it is recommended you set your PollingOpts.Timeout value to be slightly bigger (eg, +1).
	GetUpdatesOpts *gotgbot.GetUpdatesOpts
}

// StartPolling starts polling updates from telegram using getUpdates long-polling.
// See PollingOpts for optional values to set in production environments.
func (u *Updater) StartPolling(b *gotgbot.Bot, opts *PollingOpts) error {
	// This logic is currently mostly duplicated over from the generated getUpdates code.
	// This is a performance improvement to avoid:
	//  - needing to re-allocate new url.values structs.
	//  - needing to convert the 'opt' values to strings.
	//  - unnecessary unmarshalling of multiple full Update structs.
	v := map[string]any{}
	var reqOpts *gotgbot.RequestOpts

	if opts != nil {
		if opts.EnableWebhookDeletion || opts.DropPendingUpdates {
			// For polling to work, we want to make sure we don't have an existing webhook.
			// Extra perk - we can also use this to drop pending updates!
			_, err := b.DeleteWebhook(&gotgbot.DeleteWebhookOpts{
				DropPendingUpdates: opts.DropPendingUpdates,
				RequestOpts:        reqOpts,
			})
			if err != nil {
				return fmt.Errorf("failed to delete webhook: %w", err)
			}
		}

		if updateOpts := opts.GetUpdatesOpts; updateOpts != nil {
			if updateOpts.RequestOpts != nil {
				reqOpts = updateOpts.RequestOpts
			}

			if updateOpts.Offset != 0 {
				v["offset"] = strconv.FormatInt(updateOpts.Offset, 10)
			}
			if updateOpts.Limit != 0 {
				v["limit"] = strconv.FormatInt(updateOpts.Limit, 10)
			}
			if updateOpts.Timeout != 0 {
				v["timeout"] = strconv.FormatInt(updateOpts.Timeout, 10)
			}
			if updateOpts.AllowedUpdates != nil {
				bs, err := json.Marshal(updateOpts.AllowedUpdates)
				if err != nil {
					return fmt.Errorf("failed to marshal field allowed_updates: %w", err)
				}
				v["allowed_updates"] = string(bs)
			}
		}
	}

	ctx, closeFn := context.WithCancel(context.Background())

	bData, err := u.botMapping.addPollingBot(b, closeFn)
	if err != nil {
		return fmt.Errorf("failed to add bot with long polling: %w", err)
	}

	u.startDispatcher(b, bData.updateChan)

	bData.updateWriterControl.Add(1)
	go func() {
		// defer, so it gets called even in case of panics.
		defer bData.updateWriterControl.Done()

		u.pollingLoop(ctx, bData, reqOpts, v)
	}()

	return nil
}

func (u *Updater) pollingLoop(ctx context.Context, bData *botData, opts *gotgbot.RequestOpts, v map[string]any) {
	for {
		// Check if updater loop has been terminated.
		if bData.shouldStopUpdates() {
			return
		}

		// Manually craft the getUpdate calls to improve memory management, reduce json parsing overheads, and
		// unnecessary reallocation of url.Values in the polling loop.
		r, err := bData.bot.RequestWithContext(ctx, "getUpdates", v, opts)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				// context cancelled; means the bot was stopped gracefully through Updater.StopBot
				return
			}

			if u.UnhandledErrFunc != nil {
				u.UnhandledErrFunc(err)
			} else {
				u.Logger.Error("failed to get updates; sleeping 1s", "error", err)
				time.Sleep(time.Second)
			}
			continue

		} else if len(r) == 0 {
			continue
		}

		var rawUpdates []json.RawMessage
		if err := json.Unmarshal(r, &rawUpdates); err != nil {
			if u.UnhandledErrFunc != nil {
				u.UnhandledErrFunc(err)
			} else {
				u.Logger.Error("failed to unmarshal updates", "error", err)
			}
			continue
		}

		if len(rawUpdates) == 0 {
			continue
		}

		var lastUpdate struct {
			UpdateId int64 `json:"update_id"`
		}

		// Only unmarshal the last update, so we can get the next update ID.
		if err := json.Unmarshal(rawUpdates[len(rawUpdates)-1], &lastUpdate); err != nil {
			if u.UnhandledErrFunc != nil {
				u.UnhandledErrFunc(err)
			} else {
				u.Logger.Error("failed to unmarshal last update", "error", err)
			}
			continue
		}

		v["offset"] = strconv.FormatInt(lastUpdate.UpdateId+1, 10)

		for _, updData := range rawUpdates {
			bData.updateChan <- updData
		}
	}
}

// Idle starts an infinite loop to avoid the program exciting while the background threads handle updates.
func (u *Updater) Idle() {
	<-u.idleCtx.Done()
}

// Stop calls StopWithContext with a background context.
func (u *Updater) Stop() error {
	return u.StopWithContext(context.Background())
}

// StopWithContext stops the current updater and dispatcher instances, using the given context to bound the webhook
// server shutdown.
//
// When using long polling, StopWithContext() will wait for the getUpdates call to return, which may cause a delay due
// to the request timeout.
func (u *Updater) StopWithContext(ctx context.Context) error {
	// Stop any running servers.
	if u.webhookServer != nil {
		err := u.webhookServer.Shutdown(ctx)
		if err != nil {
			return fmt.Errorf("failed to shutdown server: %w", err)
		}
	}

	// Close all existing bot channels.
	u.StopAllBots()

	// Wait for dispatchers to drain the closed channels before stopping them.
	u.dispatcherLoops.Wait()
	u.Dispatcher.Stop()

	// Finally, stop idling.
	u.stopIdling()
	return nil
}

func (u *Updater) startDispatcher(b *gotgbot.Bot, updates <-chan json.RawMessage) {
	u.dispatcherLoops.Add(1)
	go func() {
		defer u.dispatcherLoops.Done()
		u.Dispatcher.Start(b, updates)
	}()
}

func (u *Updater) StopBot(token string) bool {
	bData, ok := u.botMapping.removeBot(token)
	if !ok {
		return false
	}

	bData.stop()
	return true
}

func (u *Updater) StopAllBots() {
	for _, bData := range u.botMapping.removeAllBots() {
		bData.stop()
	}
}

// StartWebhook starts the webhook server for a single bot instance.
// This does NOT set the webhook on telegram - this should be done by the caller.
// The opts parameter allows for specifying various webhook settings.
func (u *Updater) StartWebhook(b *gotgbot.Bot, urlPath string, opts WebhookOpts) error {
	if u.webhookServer != nil {
		return ErrExpectedEmptyServer
	}

	err := u.AddWebhook(b, urlPath, &AddWebhookOpts{SecretToken: opts.SecretToken})
	if err != nil {
		return fmt.Errorf("failed to add webhook: %w", err)
	}

	return u.StartServer(opts)
}

// AddWebhookOpts stores any optional parameters for the Updater.AddWebhook method.
type AddWebhookOpts struct {
	// The secret token to be used to validate webhook authenticity.
	SecretToken string
}

// AddWebhook prepares the webhook server to receive webhook updates for one bot, on a specific path.
func (u *Updater) AddWebhook(b *gotgbot.Bot, urlPath string, opts *AddWebhookOpts) error {
	// An empty urlPath is rejected to avoid accidentally serving on an unintended path.
	// To receive webhooks on the root path, pass "/" explicitly.
	if urlPath == "" {
		return fmt.Errorf("expected a non-empty url path: %w", ErrEmptyPath)
	}

	secretToken := ""
	if opts != nil {
		secretToken = opts.SecretToken
	}

	bData, err := u.botMapping.addWebhookBot(b, urlPath, secretToken)
	if err != nil {
		return fmt.Errorf("failed to add webhook for bot: %w", err)
	}

	// Webhook has been added; relevant dispatcher should also be started.
	u.startDispatcher(b, bData.updateChan)
	return nil
}

// SetAllBotWebhooks sets all the webhooks for the bots that have been added to this updater via AddWebhook.
func (u *Updater) SetAllBotWebhooks(domain string, opts *gotgbot.SetWebhookOpts) error {
	for _, data := range u.botMapping.getBots() {
		if !data.isWebhook {
			continue
		}
		_, err := data.bot.SetWebhook(strings.Join([]string{strings.TrimSuffix(domain, "/"), data.urlPath}, "/"), opts)
		if err != nil {
			// Extract the botID, so we don't intentionally log the token
			botId, _, _ := strings.Cut(data.bot.Token, ":")
			return fmt.Errorf("failed to set webhook for %s: %w", botId, err)
		}
	}
	return nil
}

// GetHandlerFunc returns the http.HandlerFunc responsible for processing incoming webhook updates.
// It is provided to allow for an alternative to the StartServer method using a user-defined http server.
func (u *Updater) GetHandlerFunc(pathPrefix string) http.HandlerFunc {
	return u.botMapping.getHandlerFunc(u.Logger, u.UnhandledErrFunc, pathPrefix)
}

// StartServer starts the webhook server for all the bots added via AddWebhook.
// It is recommended to call this BEFORE calling setWebhooks.
// The opts parameter allows for specifying TLS settings.
func (u *Updater) StartServer(opts WebhookOpts) error {
	var tls bool
	switch {
	case opts.CertFile == "" && opts.KeyFile == "":
		tls = false
	case opts.CertFile != "" && opts.KeyFile != "":
		tls = true
	default:
		return ErrMissingCertOrKeyFile
	}

	// Check this before listening, so a rejected call doesn't leave a listener open.
	if u.webhookServer != nil {
		return ErrExpectedEmptyServer
	}

	var lc net.ListenConfig
	// TODO: Expose Listen context
	ln, err := lc.Listen(context.Background(), opts.GetListenNet(), opts.ListenAddr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s:%s: %w", opts.GetListenNet(), opts.ListenAddr, err)
	}

	u.webhookServer = &http.Server{
		Handler:           u.GetHandlerFunc("/"),
		ReadTimeout:       opts.ReadTimeout,
		ReadHeaderTimeout: opts.ReadHeaderTimeout,
	}

	go func() {
		if tls {
			err = u.webhookServer.ServeTLS(ln, opts.CertFile, opts.KeyFile)
		} else {
			err = u.webhookServer.Serve(ln)
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			panic("http server failed: " + err.Error())
		}
	}()

	return nil
}
