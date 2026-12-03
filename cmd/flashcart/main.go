package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/viktoriakarta/golang-flashcart/internal/core/config"
	shop "github.com/viktoriakarta/golang-flashcart/internal/core/domain"
	"github.com/viktoriakarta/golang-flashcart/internal/core/logger"
	httpapi "github.com/viktoriakarta/golang-flashcart/internal/core/transport/http"
	"github.com/viktoriakarta/golang-flashcart/internal/features/outbox/worker"
)

func main() {
	if err := logger.Init(); err != nil {
		panic(err)
	}

	if err := run(); err != nil {
		logger.Error("server stopped", "error", err)
		logger.Sync()
		os.Exit(1)
	}
	logger.Sync()
}

func run() error {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	initCtx, cancelInit := context.WithTimeout(ctx, 20*time.Second)
	store, closeStore, err := openStore(initCtx, cfg.DatabaseURL)
	cancelInit()
	if err != nil {
		return err
	}
	defer closeStore()

	if cfg.UserToken == "demo-user" || cfg.AdminToken == "demo-admin" {
		logger.Warn("demo credentials; bind only to localhost")
	}

	// Start the background workers independently of HTTP requests.
	pool := worker.Pool{
		Store:       store,
		Workers:     cfg.Workers,
		Poll:        200 * time.Millisecond,
		Lease:       15 * time.Second,
		Timeout:     3 * time.Second,
		MaxAttempts: 5,
	}
	if cfg.DemoRetry {
		pool.Prepare = func(_ context.Context, event shop.Event) error {
			if event.Attempts == 1 {
				return errors.New("simulated notification failure")
			}
			return nil
		}
	}

	workerCtx, stopWorkers := context.WithCancel(context.Background())
	defer stopWorkers()

	workersDone := make(chan struct{})
	go func() {
		defer close(workersDone)
		pool.Run(workerCtx)
	}()

	// Start HTTP server and wait for an error or termination signal.
	handler := httpapi.New(store, httpapi.Config{
		UserToken:  cfg.UserToken,
		AdminToken: cfg.AdminToken,
	})
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("listening", "address", server.Addr)
		serverErr <- server.ListenAndServe()
	}()

	var result error
	select {
	case <-ctx.Done():
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			result = err
		}
	}

	// Stop accepting requests before stopping workers and closing the database.
	shutdownCtx, cancelShutdown := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancelShutdown()

	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
		if result == nil {
			result = err
		}
	}

	stopWorkers()
	<-workersDone

	return result
}
