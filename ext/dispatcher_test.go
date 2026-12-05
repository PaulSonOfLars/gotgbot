package ext

import (
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
)

func TestDispatcherStop(t *testing.T) {
	d := NewDispatcher(nil)

	go d.Start(nil, make(chan json.RawMessage))

	waited := false
	d.waitGroup.Add(1)
	d.limiter <- struct{}{}

	// imitate a "wait"
	go func() {
		time.Sleep(time.Second)
		waited = true

		<-d.limiter
		d.waitGroup.Done()
	}()

	d.Stop()
	if !waited {
		t.Errorf("Dispatcher was stopped before the updates were done being handled.")
	}

}

func TestLimitedDispatcherStop(t *testing.T) {
	d := NewDispatcher(&DispatcherOpts{
		MaxRoutines: DefaultMaxRoutines,
	})

	if cap(d.limiter) != DefaultMaxRoutines {
		t.Errorf("Expected limiter to be of max size %d, got %d", DefaultMaxRoutines, cap(d.limiter))
	}

	go d.Start(nil, make(chan json.RawMessage))
	d.Stop() // ensure no panics
}

func TestUnlimitedDispatcherStop(t *testing.T) {
	d := NewDispatcher(&DispatcherOpts{
		MaxRoutines: -1,
	})

	if d.limiter != nil {
		t.Errorf("Expected limiter to be nil for unlimited dispatcher")
	}

	go d.Start(nil, make(chan json.RawMessage))
	d.Stop() // ensure no panics
}

func TestDispatcherStopIdempotent(t *testing.T) {
	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))
	raw, err := json.Marshal(gotgbot.Update{UpdateId: 1, Message: &gotgbot.Message{Text: "hi"}})
	if err != nil {
		t.Fatalf("marshal update: %v", err)
	}

	for _, maxRoutines := range []int{0, 1, -1} {
		d := NewDispatcher(&DispatcherOpts{MaxRoutines: maxRoutines, Logger: discardLog})
		d.Stop()
		d.Stop()

		var handled atomic.Int32
		d.AddHandler(DummyHandler{F: func(_ *gotgbot.Bot, _ *Context) error {
			handled.Add(1)
			return nil
		}})

		updates := make(chan json.RawMessage, 1)
		updates <- raw
		close(updates)
		d.Start(&gotgbot.Bot{}, updates)
		d.Stop()
		d.Stop()
		if got := handled.Load(); got != 1 {
			t.Fatalf("maxRoutines=%d: handled=%d, want 1", maxRoutines, got)
		}
	}
}

func TestDispatcherConcurrentStopWaitsForInFlightHandler(t *testing.T) {
	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := NewDispatcher(&DispatcherOpts{Logger: discardLog})

	started := make(chan struct{})
	release := make(chan struct{})
	d.AddHandler(DummyHandler{F: func(_ *gotgbot.Bot, _ *Context) error {
		close(started)
		<-release
		return nil
	}})

	raw, err := json.Marshal(gotgbot.Update{UpdateId: 1, Message: &gotgbot.Message{Text: "hold"}})
	if err != nil {
		t.Fatalf("marshal update: %v", err)
	}
	updates := make(chan json.RawMessage, 1)
	updates <- raw
	close(updates)
	d.Start(&gotgbot.Bot{}, updates)
	<-started

	done := make(chan struct{}, 2)
	for range 2 {
		go func() {
			d.Stop()
			done <- struct{}{}
		}()
	}
	select {
	case <-done:
		t.Fatal("Stop returned while handler was still running")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	for range 2 {
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("Stop did not return after handler finished")
		}
	}
}

func BenchmarkDispatcher(b *testing.B) {
	d := NewDispatcher(nil)

	wg := sync.WaitGroup{}
	d.AddHandler(DummyHandler{F: func(b *gotgbot.Bot, ctx *Context) error {
		wg.Done()
		return nil
	}})

	updateChan := make(chan json.RawMessage)

	go d.Start(&gotgbot.Bot{}, updateChan)

	upd, err := json.Marshal(gotgbot.Update{Message: &gotgbot.Message{Text: "test"}})
	if err != nil {
		b.Fatalf("failed to marshal test msg: %s", err.Error())
	}

	for i := 0; i < b.N; i++ {
		wg.Add(1)
		go func() { updateChan <- upd }()
	}

	wg.Wait()
	d.Stop()
}
