package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"bidflow/internal/config"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.Info("bidflow worker started", "instance_id", cfg.InstanceID)
	<-ctx.Done()
	logger.Info("bidflow worker stopped", "instance_id", cfg.InstanceID)
}
