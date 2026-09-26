package http

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/tracing"
)

const maxBodyBytes = 16 << 10

type AppConfig struct {
	AllowedOrigin string
	ReadTimeout   time.Duration
	WriteTimeout  time.Duration
	IdleTimeout   time.Duration
}

func NewApp(h *Handler, cfg AppConfig, log *slog.Logger) *fiber.App {
	app := fiber.New(fiber.Config{
		AppName:       "auth-service",
		BodyLimit:     maxBodyBytes,
		ReadTimeout:   cfg.ReadTimeout,
		WriteTimeout:  cfg.WriteTimeout,
		IdleTimeout:   cfg.IdleTimeout,
		StrictRouting: true,
		ErrorHandler:  handleError(log),
	})

	// Outermost first: logging must wrap the error mapping so it sees the final
	// status, not the unhandled error.
	app.Use(requestid.New(requestid.Config{
		Header:    tracing.RequestIDHeader,
		Generator: uuid.NewString,
	}))

	if cfg.AllowedOrigin != "" {
		app.Use(cors.New(cors.Config{
			AllowOrigins: []string{cfg.AllowedOrigin},
			AllowMethods: []string{fiber.MethodGet, fiber.MethodPost, fiber.MethodOptions},
			AllowHeaders: []string{"Content-Type", "Authorization", tracing.RequestIDHeader},
			MaxAge:       600,
		}))
	}

	app.Use(withLogging(log))
	app.Use(withErrorMapping(log))
	app.Use(recover.New(recover.Config{
		EnableStackTrace: true,
		StackTraceHandler: func(c fiber.Ctx, e any) {
			log.Error("panic recovered",
				slog.Any("panic", e),
				slog.String("path", c.Path()),
				slog.String("request_id", requestID(c)),
				slog.String("stack", stackTrace()),
			)
		},
	}))

	app.Get("/healthz", h.liveness)
	app.Get("/readyz", h.readiness)

	app.Post("/auth/register", h.register)
	app.Post("/auth/login", h.login)
	app.Get("/auth/me", h.me)

	app.Use(func(c fiber.Ctx) error {
		return fiber.NewError(http.StatusNotFound, "route not found")
	})

	return app
}
