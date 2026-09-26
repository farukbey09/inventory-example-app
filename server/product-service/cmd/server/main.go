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

	"github.com/farukbey09/inventory-example-app/server/product-service/internal/adapter/inbound/http"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/adapter/outbound/jwt"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/adapter/outbound/postgres"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/adapter/outbound/vault"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/app"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/config"
)

func main() {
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

	verificationKey, err := resolveVerificationKey(ctx, cfg, log)
	if err != nil {
		return err
	}

	verifier, err := jwt.NewVerifier(jwt.Options{
		Secret:   verificationKey,
		Issuer:   cfg.JWTIssuer,
		Audience: cfg.JWTAudience,
		Now:      time.Now,
	})
	if err != nil {
		return fmt.Errorf("build token verifier: %w", err)
	}

	repo := postgres.NewProductRepository(pool)
	productService := app.NewProductService(repo, time.Now)

	readiness := func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		return pool.Ping(ctx)
	}

	handler := http.NewHandler(productService, readiness, log)
	fiberApp := http.NewApp(handler, verifier, http.AppConfig{
		AllowedOrigin: cfg.CORSAllowedOrigin,
		ReadTimeout:   cfg.ReadTimeout,
		WriteTimeout:  cfg.WriteTimeout,
		IdleTimeout:   cfg.IdleTimeout,
	}, log)

	serveErr := make(chan error, 1)
	go func() {
		log.Info("listening",
			slog.String("addr", cfg.HTTPAddr),
			slog.String("service", "product-service"),
		)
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

// resolveVerificationKey returns the HS256 key, from Vault when it is configured
// and from the environment otherwise. It must resolve to the same value
// auth-service signs with, which is why both read the same Vault path.
func resolveVerificationKey(ctx context.Context, cfg config.Config, log *slog.Logger) (string, error) {
	if cfg.VaultAddr == "" {
		log.Warn("reading the jwt verification key from the environment; set VAULT_ADDR to read it from vault")
		return cfg.JWTSecret, nil
	}

	ctx, cancel := context.WithTimeout(ctx, cfg.VaultTimeout)
	defer cancel()

	client, err := vault.Login(ctx, vault.Config{
		Address: cfg.VaultAddr,
		Role:    cfg.VaultRole,
		KVMount: cfg.VaultKVMount,
		Timeout: cfg.VaultTimeout,
	})
	if err != nil {
		return "", fmt.Errorf("authenticate to vault: %w", err)
	}

	key, err := client.ReadKey(ctx, cfg.VaultSecretPath, cfg.VaultSecretKey)
	if err != nil {
		return "", fmt.Errorf("read verification key from vault: %w", err)
	}

	log.Info("jwt verification key loaded from vault",
		slog.String("vault_addr", cfg.VaultAddr),
		slog.String("role", cfg.VaultRole),
		slog.String("path", cfg.VaultSecretPath),
	)
	return key, nil
}
