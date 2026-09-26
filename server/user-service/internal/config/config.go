// Package config reads configuration from the environment: no files, no flags,
// so the image is identical across environments and Kubernetes injects values
// through ConfigMaps and Secrets.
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

	BcryptCost int        `env:"BCRYPT_COST" envDefault:"12"`
	LogLevel   slog.Level `env:"LOG_LEVEL" envDefault:"info"`

	CORSAllowedOrigin string `env:"CORS_ALLOWED_ORIGIN" envDefault:"http://localhost:5173"`

	ReadTimeout  time.Duration `env:"READ_TIMEOUT" envDefault:"10s"`
	WriteTimeout time.Duration `env:"WRITE_TIMEOUT" envDefault:"15s"`
	IdleTimeout  time.Duration `env:"IDLE_TIMEOUT" envDefault:"60s"`

	// ShutdownTimeout must stay below the pod's terminationGracePeriodSeconds,
	// otherwise Kubernetes SIGKILLs us mid-drain.
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"15s"`

	StartupTimeout time.Duration `env:"STARTUP_TIMEOUT" envDefault:"30s"`
}

// Load reports every problem in one aggregate error rather than one per restart.
func Load() (Config, error) {
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return Config{}, fmt.Errorf("load configuration: %w", err)
	}
	return cfg, nil
}
