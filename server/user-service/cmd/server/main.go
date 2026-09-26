// Command server wires the adapters to the application layer and owns the
// process lifecycle.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/farukbey09/inventory-example-app/server/user-service/internal/adapter/inbound/http"
	"github.com/farukbey09/inventory-example-app/server/user-service/internal/adapter/outbound/hasher"
	"github.com/farukbey09/inventory-example-app/server/user-service/internal/adapter/outbound/postgres"
	"github.com/farukbey09/inventory-example-app/server/user-service/internal/app"
	"github.com/farukbey09/inventory-example-app/server/user-service/internal/config"
)

func main() {
	// The real work lives in run() so every path can use defer; os.Exit skips them.
	if err := run(); err != nil {
		slog.Error("service stopped", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	startupCtx, cancelStartup := context.WithTimeout(ctx, cfg.StartupTimeout)
	defer cancelStartup()

	pool, err := postgres.Connect(startupCtx, cfg.DatabaseDSN, cfg.DBMaxConns, log)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()

	if err := postgres.Migrate(startupCtx, pool, log); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}

	repo := postgres.NewUserRepository(pool)
	passwords := hasher.NewBcrypt(cfg.BcryptCost)

	userService := app.NewUserService(repo, passwords, time.Now)

	readiness := func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		return pool.Ping(ctx)
	}

	handler := http.NewHandler(userService, readiness, log)
	fiberApp := http.NewApp(handler, http.AppConfig{
		AllowedOrigin: cfg.CORSAllowedOrigin,
		ReadTimeout:   cfg.ReadTimeout,
		WriteTimeout:  cfg.WriteTimeout,
		IdleTimeout:   cfg.IdleTimeout,
	}, log)

	serveErr := make(chan error, 1)
	go func() {
		log.Info("listening",
			slog.String("addr", cfg.HTTPAddr),
			slog.String("service", "user-service"),
		)
		// The startup banner is not JSON and would break log ingestion.
		serveErr <- fiberApp.Listen(cfg.HTTPAddr, fiber.ListenConfig{
			DisableStartupMessage: true,
		})
	}()

	select {
	case err := <-serveErr:
		if err != nil {
			return fmt.Errorf("http server: %w", err)
		}
		return nil

	case <-ctx.Done():
		log.Info("shutdown signal received, draining",
			slog.Duration("timeout", cfg.ShutdownTimeout),
		)

		if err := fiberApp.ShutdownWithTimeout(cfg.ShutdownTimeout); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		if err := <-serveErr; err != nil {
			return fmt.Errorf("http server: %w", err)
		}

		log.Info("shutdown complete")
		return nil
	}
}
