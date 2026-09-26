// Package config reads configuration from the environment.
package config

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"
)

type Config struct {
	HTTPAddr string `env:"HTTP_ADDR" envDefault:":8080"`

	// UserServiceBaseURL points at user-service. Inside Kubernetes this is the
	// Service DNS name, e.g. http://user-service:8080.
	UserServiceBaseURL string `env:"USER_SERVICE_BASE_URL,required,notEmpty"`

	// UserServiceTimeout bounds a single call. Retries multiply it, so
	// timeout × (1 + retries) must stay under this service's own WriteTimeout.
	UserServiceTimeout time.Duration `env:"USER_SERVICE_TIMEOUT" envDefault:"3s"`
	UserServiceRetries int           `env:"USER_SERVICE_RETRIES" envDefault:"2"`
	UserServiceBackoff time.Duration `env:"USER_SERVICE_BACKOFF" envDefault:"100ms"`

	// JWTSecret signs the HS256 tokens. Optional when Vault is configured, which
	// is the point: in the cluster the key never appears in the pod spec at all.
	JWTSecret   string        `env:"JWT_SECRET"`
	JWTTTL      time.Duration `env:"JWT_TTL" envDefault:"15m"`
	JWTIssuer   string        `env:"JWT_ISSUER" envDefault:"auth-service"`
	JWTAudience string        `env:"JWT_AUDIENCE" envDefault:"inventory"`

	// Vault. When VaultAddr is set the signing key is read from Vault with the
	// pod's ServiceAccount, and JWT_SECRET is not needed. When it is empty the
	// service falls back to JWT_SECRET, which is what keeps `make run` and the
	// compose setup working without a Vault.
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

	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"15s"`
}

func Load() (Config, error) {
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return Config{}, fmt.Errorf("load configuration: %w", err)
	}
	// One of the two has to provide the signing key. Catching it here means a
	// misconfigured Deployment fails at startup with a clear message instead of
	// at the first login attempt.
	if cfg.VaultAddr == "" && cfg.JWTSecret == "" {
		return Config{}, fmt.Errorf("either JWT_SECRET or VAULT_ADDR must be set")
	}
	return cfg, nil
}
