package http

import (
	"log/slog"
	"net/http"
	"runtime"
	"time"

	"github.com/gofiber/fiber/v3"
)

const requestIDHeader = "X-Request-Id"

// withErrorMapping converts handler errors into responses here rather than only in
// fiber.Config.ErrorHandler, which Fiber invokes outside the middleware chain —
// there, the access log below would record 200 for a failed request.
func withErrorMapping(log *slog.Logger) fiber.Handler {
	mapErr := handleError(log)

	return func(c fiber.Ctx) error {
		if err := c.Next(); err != nil {
			return mapErr(c, err)
		}
		return nil
	}
}

// withLogging emits one structured line per request. Probes log at debug level:
// Kubernetes hits them every few seconds per pod.
func withLogging(log *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()

		err := c.Next()

		status := c.Response().StatusCode()
		path := c.Path()

		level := slog.LevelInfo
		switch {
		case path == "/healthz" || path == "/readyz":
			level = slog.LevelDebug
		case status >= http.StatusInternalServerError:
			level = slog.LevelError
		}

		log.Log(c, level, "request",
			slog.String("method", c.Method()),
			slog.String("path", path),
			slog.Int("status", status),
			slog.Int("bytes", len(c.Response().Body())),
			slog.Duration("duration", time.Since(start)),
			slog.String("request_id", requestID(c)),
		)

		return err
	}
}

func stackTrace() string {
	buf := make([]byte, 8<<10)
	n := runtime.Stack(buf, false)
	return string(buf[:n])
}
