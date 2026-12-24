// Command server is the VaboBD backend API entrypoint.
package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/db"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/email"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/server"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/wallet"
)

func main() {
	os.Exit(run())
}

func run() int {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		return healthcheck()
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("configuration invalid", slog.String("error", err.Error()))
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database startup failed", slog.String("error", err.Error()))
		return 1
	}
	defer pool.Close()

	go email.NewWorker(pool, cfg, logger).Run(ctx)
	go wallet.NewService(pool, auth.NewService(cfg, pool), cfg.AuthEncryptionKey).
		WithLogger(logger).Run(ctx)

	app := server.New(cfg, pool, logger)
	addr := ":" + strconv.Itoa(cfg.Port)
	logger.Info("server starting", slog.String("addr", addr), slog.String("base_url", cfg.BaseURL))

	if err := app.Listen(addr, fiber.ListenConfig{
		GracefulContext:       ctx,
		ShutdownTimeout:       10 * time.Second,
		DisableStartupMessage: true,
	}); err != nil {
		logger.Error("server stopped with error", slog.String("error", err.Error()))
		return 1
	}
	logger.Info("server stopped")
	return 0
}

// healthcheck is used by the container HEALTHCHECK because the final image has
// no shell or HTTP client.
func healthcheck() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort("127.0.0.1", port) + "/healthz")
	if err != nil {
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
