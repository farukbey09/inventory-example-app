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
)

const maxBodyBytes = 64 << 10

type AppConfig struct {
	// AllowedOrigin is the browser origin permitted by CORS. Empty disables it.
	AllowedOrigin string

	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
}

func NewApp(h *Handler, cfg AppConfig, log *slog.Logger) *fiber.App {
	app := fiber.New(fiber.Config{
		AppName:       "user-service",
		BodyLimit:     maxBodyBytes,
		ReadTimeout:   cfg.ReadTimeout,
		WriteTimeout:  cfg.WriteTimeout,
		IdleTimeout:   cfg.IdleTimeout,
		StrictRouting: true,
		ErrorHandler:  handleError(log),
	})

	// Order matters, outermost first: logging must wrap the error mapping so it
	// sees the final status, not the unhandled error.
	app.Use(requestid.New(requestid.Config{
		Header:    requestIDHeader,
		Generator: uuid.NewString,
	}))

	if cfg.AllowedOrigin != "" {
		app.Use(cors.New(cors.Config{
			// A concrete origin, not "*": browsers reject a wildcard on requests
			// carrying an Authorization header.
			AllowOrigins: []string{cfg.AllowedOrigin},
			AllowMethods: []string{
				fiber.MethodGet, fiber.MethodPost, fiber.MethodPatch,
				fiber.MethodDelete, fiber.MethodOptions,
			},
			AllowHeaders: []string{"Content-Type", "Authorization", requestIDHeader},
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

	app.Post("/users", h.create)
	app.Get("/users", h.list)
	app.Get("/users/:id", h.get)
	app.Patch("/users/:id", h.update)
	app.Delete("/users/:id", h.delete)

	app.Post("/internal/users/verify", h.verifyCredentials)

	// Route unmatched paths through our mapper so the error body matches every
	// other failure.
	app.Use(func(c fiber.Ctx) error {
		return fiber.NewError(http.StatusNotFound, "route not found")
	})

	return app
}
