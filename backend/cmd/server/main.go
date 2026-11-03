package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"startup-kursach/backend/internal/config"
	"startup-kursach/backend/internal/httpapi"
	"startup-kursach/backend/internal/monitor"
	"startup-kursach/backend/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	c, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	poolConfig, err := pgxpool.ParseConfig(c.DatabaseURL)
	if err != nil {
		return errors.New("invalid DATABASE_URL")
	}
	poolConfig.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(startup, poolConfig)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err = pool.Ping(startup); err != nil {
		return err
	}
	if err = store.Migrate(startup, pool); err != nil {
		return err
	}
	db := &store.Store{Pool: pool}
	m := &monitor.Monitor{Store: db, Probe: monitor.TLSProbe{Timeout: c.CheckTimeout}.Probe, Interval: c.CheckInterval, Logger: logger}
	handler, err := httpapi.New(db, m, c, logger)
	if err != nil {
		return err
	}
	server := &http.Server{Addr: c.HTTPAddr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	workerDone := make(chan struct{})
	go func() { defer close(workerDone); m.Run(workerCtx) }()
	serverErr := make(chan error, 1)
	go func() {
		logger.Info("HTTP server listening", "address", c.HTTPAddr)
		serverErr <- server.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
	case err = <-serverErr:
	}
	stopWorker()
	shutdown, shutdownCancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer shutdownCancel()
	if shutdownErr := server.Shutdown(shutdown); shutdownErr != nil {
		_ = server.Close()
		if err == nil {
			err = shutdownErr
		}
	}
	<-workerDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
