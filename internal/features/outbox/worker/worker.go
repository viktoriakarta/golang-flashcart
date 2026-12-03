// Package worker implements a bounded worker pool and retry policy.
package worker

import (
	"context"
	"sync"
	"time"

	"github.com/viktoriakarta/golang-flashcart/internal/core/domain"
	"github.com/viktoriakarta/golang-flashcart/internal/core/logger"
)

type Pool struct {
	Store       shop.Store
	Workers     int
	Poll        time.Duration
	Lease       time.Duration
	Timeout     time.Duration
	MaxAttempts int
	Prepare     func(context.Context, shop.Event) error
}

func (p Pool) Run(ctx context.Context) {
	var wg sync.WaitGroup

	for i := 0; i < p.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.loop(ctx)
		}()
	}

	wg.Wait()
}

func (p Pool) loop(ctx context.Context) {
	for ctx.Err() == nil {
		operationCtx, cancel := context.WithTimeout(ctx, p.Timeout)
		event, claimed, err := p.Store.Claim(
			operationCtx,
			p.Lease,
			p.MaxAttempts,
		)
		cancel()

		if err != nil {
			if ctx.Err() == nil {
				logger.Error("claim event", "error", err)
			}
		} else if claimed {
			p.process(event)
			continue
		}

		timer := time.NewTimer(p.Poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// Already-claimed jobs get a bounded chance to finish even after shutdown starts.
func (p Pool) process(event shop.Event) {
	ctx, cancel := context.WithTimeout(context.Background(), p.Timeout)
	defer cancel()

	var err error
	if p.Prepare != nil {
		err = p.Prepare(ctx, event)
	}
	if err == nil {
		err = p.Store.Deliver(ctx, event)
		if err == nil {
			logger.Info("notification saved", "event_id", event.ID)
			return
		}
	}

	retryDelay := time.Second * time.Duration(1<<min(event.Attempts-1, 5))
	operationCtx, stop := context.WithTimeout(context.Background(), p.Timeout)
	defer stop()
	failErr := p.Store.Fail(
		operationCtx,
		event,
		retryDelay,
		p.MaxAttempts,
	)
	if failErr != nil {
		logger.Warn("event retry deferred to lease expiry", "event_id", event.ID, "error", failErr)
	} else {
		logger.Warn(
			"event failed",
			"event_id", event.ID,
			"attempt", event.Attempts,
			"error", err,
		)
	}
}
