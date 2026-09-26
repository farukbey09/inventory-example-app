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

	"github.com/farukbey09/inventory-example-app/server/product-service/internal/app/port"
)

const maxBodyBytes = 64 << 10

type AppConfig struct {
	AllowedOrigin string
	ReadTimeout   time.Duration
	WriteTimeout  time.Duration
	IdleTimeout   time.Duration
}

func NewApp(h *Handler, verifier port.TokenVerifier, cfg AppConfig, log *slog.Logger) *fiber.App {
	app := fiber.New(fiber.Config{
		AppName:       "product-service",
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
		Header:    requestIDHeader,
		Generator: uuid.NewString,
	}))

	if cfg.AllowedOrigin != "" {
		app.Use(cors.New(cors.Config{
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

	// Probes stay unauthenticated: the kubelet has no token to present.
	app.Get("/healthz", h.liveness)
	app.Get("/readyz", h.readiness)

	// Everything under /products requires a valid token from auth-service.
	auth := requireActor(verifier)

	app.Post("/products", auth, h.create)
	app.Get("/products", auth, h.list)
	app.Get("/products/:id", auth, h.get)
	app.Patch("/products/:id", auth, h.update)
	app.Delete("/products/:id", auth, h.delete)

	app.Post("/products/:id/movements", auth, h.recordMovement)
	app.Get("/products/:id/movements", auth, h.movements)

	app.Use(func(c fiber.Ctx) error {
		return fiber.NewError(http.StatusNotFound, "route not found")
	})

	return app
}
