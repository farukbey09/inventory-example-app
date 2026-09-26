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

	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/adapter/inbound/http"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/adapter/outbound/jwt"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/adapter/outbound/userclient"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/adapter/outbound/vault"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/app"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/config"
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

	users, err := userclient.New(userclient.Options{
		BaseURL:    cfg.UserServiceBaseURL,
		Timeout:    cfg.UserServiceTimeout,
		MaxRetries: cfg.UserServiceRetries,
		Backoff:    cfg.UserServiceBackoff,
		Logger:     log,
	})
	if err != nil {
		return fmt.Errorf("build user-service client: %w", err)
	}

	signingKey, err := resolveSigningKey(ctx, cfg, log)
	if err != nil {
		return err
	}

	tokens, err := jwt.NewIssuer(jwt.Options{
		Secret:   signingKey,
		TTL:      cfg.JWTTTL,
		Issuer:   cfg.JWTIssuer,
		Audience: cfg.JWTAudience,
		Now:      time.Now,
	})
	if err != nil {
		return fmt.Errorf("build token issuer: %w", err)
	}

	authService := app.NewAuthService(users, tokens)

	readiness := func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		return users.Health(ctx)
	}

	handler := http.NewHandler(authService, readiness, time.Now, log)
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
			slog.String("service", "auth-service"),
			slog.String("user_service", cfg.UserServiceBaseURL),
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

// resolveSigningKey returns the HS256 key, from Vault when it is configured and
// from the environment otherwise.
//
// It is read once, at startup. Rotating the key therefore needs a rollout — which
// is the same thing a changed Kubernetes Secret would need, because the chart
// rolls pods on a Secret checksum. Picking up a rotation without a restart is what
// the Vault Agent sidecar (or a watcher on a projected file) is for, and it would
// mean giving the token issuer a way to swap its key mid-flight.
func resolveSigningKey(ctx context.Context, cfg config.Config, log *slog.Logger) (string, error) {
	if cfg.VaultAddr == "" {
		log.Warn("reading the jwt signing key from the environment; set VAULT_ADDR to read it from vault")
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
		return "", fmt.Errorf("read signing key from vault: %w", err)
	}

	log.Info("jwt signing key loaded from vault",
		slog.String("vault_addr", cfg.VaultAddr),
		slog.String("role", cfg.VaultRole),
		slog.String("path", cfg.VaultSecretPath),
		// The key itself is never logged — only where it came from.
	)
	return key, nil
}
