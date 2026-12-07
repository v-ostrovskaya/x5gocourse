package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/repository/postgres"
	"example.com/order-service/internal/service"
)

// @title Orders API
// @version 1.0
// @description Order management service with PostgreSQL persistence.
// @BasePath /
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("service stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}
	startupCtx, cancel := context.WithTimeout(signalCtx, cfg.startupTimeout)
	db, err := postgres.Open(startupCtx, cfg.dsn, cfg.maxOpen, cfg.maxIdle)
	cancel()
	if err != nil {
		return err
	}
	defer db.Close()
	repo := postgres.NewOrderRepository(db)
	server := &http.Server{
		Addr:              cfg.addr,
		Handler:           handler.NewRouter(service.NewOrderService(repo), logger, cfg.requestTimeout),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      cfg.requestTimeout + 5*time.Second,
		IdleTimeout:       60 * time.Second,
	}
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.Info("starting HTTP server", "address", listener.Addr().String())
	return serve(signalCtx, stop, server, listener, logger, cfg.shutdownTimeout)
}
