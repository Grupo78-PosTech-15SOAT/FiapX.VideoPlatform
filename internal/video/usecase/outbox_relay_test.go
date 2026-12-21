package usecase

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

type fakeOutbox struct {
	mu      sync.Mutex
	pending []OutboxEvent
}

func (f *fakeOutbox) RelayPending(ctx context.Context, limit int, publish PublishFunc) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for len(f.pending) > 0 && n < limit {
		if err := publish(ctx, f.pending[0].RoutingKey, f.pending[0].Payload); err != nil {
			return n, err
		}
		f.pending = f.pending[1:]
		n++
	}
	return n, nil
}

func TestOutboxRelayDrainsPendingEvents(t *testing.T) {
	store := &fakeOutbox{}
	for range 5 {
		store.pending = append(store.pending, OutboxEvent{RoutingKey: "video.uploaded", Payload: []byte("{}")})
	}

	var mu sync.Mutex
	published := 0
	publish := func(context.Context, string, []byte) error {
		mu.Lock()
		defer mu.Unlock()
		published++
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	relay := NewOutboxRelay(store, publish, 10*time.Millisecond, 2, slog.New(slog.NewTextHandler(io.Discard, nil)))
	go func() { relay.Run(ctx); close(done) }()

	deadline := time.After(2 * time.Second)
	for {
		mu.Lock()
		n := published
		mu.Unlock()
		if n == 5 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("publicados %d de 5", n)
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	<-done
}
