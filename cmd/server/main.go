package main

import (
	"context"
	"database/sql"
	"errors"
	_ "github.com/lib/pq"
	"github.com/vance1852/gofire/internal/auth"
	"github.com/vance1852/gofire/internal/httpapi"
	"github.com/vance1852/gofire/internal/platform"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	logger := platform.Logger()
	cfg, err := platform.LoadConfig()
	if err != nil {
		logger.Error("configuration failed", "error", err)
		os.Exit(2)
	}
	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		logger.Error("database open failed", "error", err)
		os.Exit(2)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = platform.ApplyMigrations(ctx, db); err != nil {
		logger.Error("migration failed", "error", err)
		os.Exit(2)
	}
	authService := auth.NewService(auth.Repository{DB: db}, 12*time.Hour)
	authCleaner := auth.Cleaner{
		Service: authService, Interval: cfg.AuthCleanupInterval,
		Retention: cfg.AuthRetention, BatchSize: cfg.AuthCleanupBatch, Logger: logger,
	}
	if err := authCleaner.Validate(); err != nil {
		logger.Error("authentication cleanup configuration failed", "error", err)
		os.Exit(2)
	}
	server := &http.Server{Addr: cfg.ListenAddr, Handler: (httpapi.Server{DB: db, Auth: authService}).Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second}
	listener, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		logger.Error("server listen failed", "addr", cfg.ListenAddr, "error", err)
		os.Exit(2)
	}
	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	cleanerResult := make(chan error, 1)
	go func() {
		cleanerResult <- authCleaner.Run(signalCtx)
	}()
	serveResult := make(chan error, 1)
	go func() {
		serveResult <- server.Serve(listener)
	}()
	logger.Info("server started", "addr", listener.Addr().String())
	select {
	case err = <-serveResult:
		stopSignals()
		if cleanupErr := <-cleanerResult; cleanupErr != nil {
			logger.Error("authentication cleanup stopped", "error", cleanupErr)
		}
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server stopped", "error", err)
			os.Exit(1)
		}
		return
	case <-signalCtx.Done():
	}
	shutdownCtx, stop := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer stop()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown failed", "error", err)
		_ = listener.Close()
		os.Exit(1)
	}
	if err = <-serveResult; !errors.Is(err, http.ErrServerClosed) {
		logger.Error("server stopped during shutdown", "error", err)
		os.Exit(1)
	}
	if err = <-cleanerResult; err != nil {
		logger.Error("authentication cleanup shutdown failed", "error", err)
		os.Exit(1)
	}
}
