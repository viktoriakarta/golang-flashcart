package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	shop "github.com/viktoriakarta/golang-flashcart/internal/core/domain"
	"github.com/viktoriakarta/golang-flashcart/internal/testutil"
)

func TestPoolRetry(t *testing.T) {
	s := testutil.NewStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	items, fp, _ := shop.Normalize([]shop.Item{{ProductID: "mouse", Quantity: 1}})
	if _, _, err := s.CreateOrder(ctx, "u", "k", fp, items); err != nil {
		t.Fatal(err)
	}
	p := Pool{
		Store:       s,
		Workers:     4,
		Poll:        10 * time.Millisecond,
		Lease:       5 * time.Second,
		Timeout:     time.Second,
		MaxAttempts: 3,
		Prepare: func(_ context.Context, event shop.Event) error {
			if event.Attempts == 1 {
				return errors.New("test failure")
			}
			return nil
		},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st, err := s.Stats(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.Delivered == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("event not delivered after retry")
}
