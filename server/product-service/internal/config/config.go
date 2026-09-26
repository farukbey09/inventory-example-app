// Package config reads configuration from the environment.
package config

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"
)

type Config struct {
	HTTPAddr    string `env:"HTTP_ADDR" envDefault:":8080"`
	DatabaseDSN string `env:"DATABASE_DSN,required,notEmpty"`

	// DBMaxConns multiplies by the replica count, so it decides whether a scaled-up
	// Deployment exhausts Postgres' max_connections.
	DBMaxConns int32 `env:"DB_MAX_CONNS" envDefault:"10"`

	// JWTSecret must match auth-service's. Optional when Vault is configured:
	// in the cluster both services read the same key from the same Vault path.
	JWTSecret   string `env:"JWT_SECRET"`
	JWTIssuer   string `env:"JWT_ISSUER" envDefault:"auth-service"`
	JWTAudience string `env:"JWT_AUDIENCE" envDefault:"inventory"`

	// Vault. When VaultAddr is set the verification key is read from Vault with
	// the pod's ServiceAccount; otherwise the service falls back to JWT_SECRET.
	VaultAddr       string        `env:"VAULT_ADDR"`
	VaultRole       string        `env:"VAULT_ROLE" envDefault:"inventory-app"`
	VaultKVMount    string        `env:"VAULT_KV_MOUNT" envDefault:"secret"`
	VaultSecretPath string        `env:"VAULT_SECRET_PATH" envDefault:"inventory/jwt"`
	VaultSecretKey  string        `env:"VAULT_SECRET_KEY" envDefault:"signing_key"`
	VaultTimeout    time.Duration `env:"VAULT_TIMEOUT" envDefault:"10s"`

	LogLevel          slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	CORSAllowedOrigin string     `env:"CORS_ALLOWED_ORIGIN" envDefault:"http://localhost:5173"`

	ReadTimeout  time.Duration `env:"READ_TIMEOUT" envDefault:"10s"`
	WriteTimeout time.Duration `env:"WRITE_TIMEOUT" envDefault:"15s"`
	IdleTimeout  time.Duration `env:"IDLE_TIMEOUT" envDefault:"60s"`

	// ShutdownTimeout must stay below the pod's terminationGracePeriodSeconds.
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"15s"`
	StartupTimeout  time.Duration `env:"STARTUP_TIMEOUT" envDefault:"30s"`
}

func Load() (Config, error) {
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return Config{}, fmt.Errorf("load configuration: %w", err)
	}
	if cfg.VaultAddr == "" && cfg.JWTSecret == "" {
		return Config{}, fmt.Errorf("either JWT_SECRET or VAULT_ADDR must be set")
	}
	return cfg, nil
}
