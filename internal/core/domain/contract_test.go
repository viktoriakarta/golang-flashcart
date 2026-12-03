package shop_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	shop "github.com/viktoriakarta/golang-flashcart/internal/core/domain"
	"github.com/viktoriakarta/golang-flashcart/internal/testutil"
)

func TestPostgresContract(t *testing.T) {
	t.Run("oversell", func(t *testing.T) {
		s := testutil.NewStore(t)
		ctx := context.Background()
		items, fp, err := shop.Normalize([]shop.Item{{ProductID: "keyboard", Quantity: 1}})
		if err != nil {
			t.Fatal(err)
		}

		var ok, stock, other atomic.Int64
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				_, _, err := s.CreateOrder(ctx, "u", fmt.Sprint(i), fp, items)
				switch {
				case err == nil:
					ok.Add(1)
				case errors.Is(err, shop.ErrStock):
					stock.Add(1)
				default:
					other.Add(1)
					t.Errorf("order: %v", err)
				}
			}(i)
		}
		close(start)
		wg.Wait()
		if ok.Load() != 10 || stock.Load() != 40 || other.Load() != 0 {
			t.Fatalf("ok=%d stock=%d other=%d", ok.Load(), stock.Load(), other.Load())
		}
		p, err := s.ListProducts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range p {
			if v.ID == "keyboard" && v.Stock != 0 {
				t.Fatal(v)
			}
		}
		st, err := s.Stats(ctx)
		if err != nil || st.Pending != 10 {
			t.Fatalf("%+v %v", st, err)
		}
	})
	t.Run("idempotency", func(t *testing.T) {
		s := testutil.NewStore(t)
		ctx := context.Background()
		items, fp, _ := shop.Normalize([]shop.Item{{ProductID: "keyboard", Quantity: 2}})
		var wg sync.WaitGroup
		var created atomic.Int64
		ids := make(chan string, 20)
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				order, replay, err := s.CreateOrder(ctx, "u", "same", fp, items)
				if err != nil {
					t.Errorf("%v", err)
					return
				}
				if !replay {
					created.Add(1)
				}
				ids <- order.ID
			}()
		}
		wg.Wait()
		close(ids)
		first := ""
		for id := range ids {
			if first == "" {
				first = id
			}
			if id != first {
				t.Fatal("duplicate order")
			}
		}
		if created.Load() != 1 {
			t.Fatal(created.Load())
		}
		changed, hash, _ := shop.Normalize([]shop.Item{{ProductID: "keyboard", Quantity: 3}})
		if _, _, err := s.CreateOrder(ctx, "u", "same", hash, changed); !errors.Is(err, shop.ErrConflict) {
			t.Fatal(err)
		}
		if _, err := s.GetOrder(ctx, "other", first); !errors.Is(err, shop.ErrNotFound) {
			t.Fatal(err)
		}
		st, err := s.Stats(ctx)
		if err != nil || st.Pending != 1 {
			t.Fatal(st, err)
		}
	})
	t.Run("rollback", func(t *testing.T) {
		s := testutil.NewStore(t)
		ctx := context.Background()
		items, fp, _ := shop.Normalize([]shop.Item{
			{ProductID: "headphones", Quantity: 1},
			{ProductID: "keyboard", Quantity: 99},
		})
		if _, _, err := s.CreateOrder(ctx, "u", "k", fp, items); !errors.Is(err, shop.ErrStock) {
			t.Fatal(err)
		}
		p, err := s.ListProducts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range p {
			if v.ID == "headphones" && v.Stock != 5 {
				t.Fatal("partial write", v)
			}
		}
		st, err := s.Stats(ctx)
		if err != nil || st.Pending != 0 {
			t.Fatal(st, err)
		}
	})
	t.Run("lease_and_retry", func(t *testing.T) {
		s := testutil.NewStore(t)
		ctx := context.Background()
		items, fp, _ := shop.Normalize([]shop.Item{{ProductID: "keyboard", Quantity: 1}})
		if _, _, err := s.CreateOrder(ctx, "u", "k", fp, items); err != nil {
			t.Fatal(err)
		}
		a, ok, err := s.Claim(ctx, time.Second, 3)
		if err != nil || !ok {
			t.Fatal(a, ok, err)
		}
		if _, ok, err = s.Claim(ctx, 5*time.Second, 3); err != nil || ok {
			t.Fatal("double claim", ok, err)
		}
		time.Sleep(1100 * time.Millisecond)
		b, ok, err := s.Claim(ctx, 5*time.Second, 3)
		if err != nil || !ok || b.Attempts != 2 {
			t.Fatal(b, ok, err)
		}
		if err = s.Deliver(ctx, a); !errors.Is(err, shop.ErrLease) {
			t.Fatal(err)
		}
		if err = s.Fail(ctx, b, 0, 3); err != nil {
			t.Fatal(err)
		}
		c, ok, err := s.Claim(ctx, 5*time.Second, 3)
		if err != nil || !ok || c.Attempts != 3 {
			t.Fatal(c, ok, err)
		}
		if err = s.Deliver(ctx, c); err != nil {
			t.Fatal(err)
		}
		st, err := s.Stats(ctx)
		if err != nil || st.Delivered != 1 || st.Pending != 0 {
			t.Fatal(st, err)
		}
	})
	t.Run("dead_letter", func(t *testing.T) {
		s := testutil.NewStore(t)
		ctx := context.Background()
		items, fp, _ := shop.Normalize([]shop.Item{{ProductID: "mouse", Quantity: 1}})
		if _, _, err := s.CreateOrder(ctx, "u", "k", fp, items); err != nil {
			t.Fatal(err)
		}
		v, ok, err := s.Claim(ctx, 5*time.Second, 1)
		if err != nil || !ok {
			t.Fatal(v, ok, err)
		}
		if err = s.Fail(ctx, v, 0, 1); err != nil {
			t.Fatal(err)
		}
		st, err := s.Stats(ctx)
		if err != nil || st.Dead != 1 {
			t.Fatal(st, err)
		}
		if _, ok, err = s.Claim(ctx, time.Second, 1); ok || err != nil {
			t.Fatal(ok, err)
		}
	})
}
