package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/ash"
	"github.com/vance1852/gofire/internal/platform"
	"github.com/vance1852/gofire/internal/repository"
	"github.com/vance1852/gofire/internal/worker"
)

func main() {
	logger := platform.Logger()
	config, err := platform.LoadStabilizationWorkerConfig()
	if err != nil {
		logger.Error("worker configuration failed", "error", err)
		os.Exit(2)
	}
	db, err := sql.Open("postgres", config.DatabaseURL)
	if err != nil {
		logger.Error("worker database open failed", "error", err)
		os.Exit(2)
	}
	defer db.Close()
	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 30*time.Second)
	if err = platform.ApplyMigrations(startupCtx, db); err == nil {
		err = db.PingContext(startupCtx)
	}
	cancelStartup()
	if err != nil {
		logger.Error("worker database startup failed", "error", err)
		os.Exit(2)
	}

	store := &ash.Repository{DB: db}
	handler := ash.StabilizationHandler{
		Store:       store,
		Stabilizer:  ash.HTTPStabilizer{Client: &http.Client{Timeout: config.RequestTimeout}, BaseURL: config.GatewayURL, Token: config.GatewayToken},
		MaxAttempts: config.MaxAttempts,
	}
	runner := worker.Worker{
		Jobs: repository.Jobs{DB: db}, Kind: ash.StabilizationJobKind,
		Interval: config.Interval, Lease: config.Lease,
		Handler: handler.Handle, Finalizer: handler.Finalize, Logger: logger,
		CleanupTimeout: config.ShutdownTimeout,
	}
	runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger.Info("stabilization worker started")
	err = runner.Run(runCtx)
	if err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("stabilization worker stopped", "error", err)
		os.Exit(1)
	}
	logger.Info("stabilization worker stopped")
}
