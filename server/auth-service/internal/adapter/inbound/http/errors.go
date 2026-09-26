package http

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gofiber/fiber/v3"

	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/domain"
)

type errorResponse struct {
	Error string `json:"error"`
	Field string `json:"field,omitempty"`
}

type apiError struct {
	status int
	msg    string
	field  string
}

func (e *apiError) Error() string { return e.msg }

func badRequest(msg, field string) error {
	return &apiError{status: http.StatusBadRequest, msg: msg, field: field}
}

// handleError is the only place that maps an error to a status code.
func handleError(log *slog.Logger) func(fiber.Ctx, error) error {
	return func(c fiber.Ctx, err error) error {
		switch {
		case errors.Is(err, domain.ErrInvalidCredentials):
			return respondError(c, http.StatusUnauthorized, "invalid credentials", "")

		case errors.Is(err, domain.ErrEmailTaken):
			return respondError(c, http.StatusConflict, "email already registered", "email")

		case errors.Is(err, domain.ErrMissingToken):
			return unauthorized(c, "authorization header is missing")

		case errors.Is(err, domain.ErrMalformedToken):
			return unauthorized(c, "authorization header is malformed")

		case errors.Is(err, domain.ErrExpiredToken):
			return unauthorized(c, "token has expired")

		case errors.Is(err, domain.ErrInvalidToken):
			return unauthorized(c, "token is invalid")

		case errors.Is(err, domain.ErrDirectoryUnavailable):
			// 503, not 401: the credentials were never checked. Telling the user
			// their password is wrong would be a lie, and one that sends them to
			// reset a password that works.
			log.Error("user directory unavailable",
				slog.String("error", err.Error()),
				slog.String("request_id", requestID(c)),
			)
			c.Set("Retry-After", "5")
			return respondError(c, http.StatusServiceUnavailable, "user directory unavailable", "")
		}

		if ve, ok := domain.AsValidationError(err); ok {
			return respondError(c, http.StatusUnprocessableEntity, ve.Msg, ve.Field)
		}

		var ae *apiError
		if errors.As(err, &ae) {
			return respondError(c, ae.status, ae.msg, ae.field)
		}

		var fe *fiber.Error
		if errors.As(err, &fe) {
			return respondError(c, fe.Code, fe.Message, "")
		}

		log.Error("unhandled error",
			slog.String("error", err.Error()),
			slog.String("path", c.Path()),
			slog.String("request_id", requestID(c)),
		)
		return respondError(c, http.StatusInternalServerError, "internal server error", "")
	}
}

// unauthorized always sends WWW-Authenticate, which is what tells a client the
// 401 is about the bearer token rather than about the credentials in the body.
func unauthorized(c fiber.Ctx, msg string) error {
	c.Set("WWW-Authenticate", `Bearer realm="auth-service"`)
	return respondError(c, http.StatusUnauthorized, msg, "")
}

func respondError(c fiber.Ctx, status int, msg, field string) error {
	return c.Status(status).JSON(errorResponse{Error: msg, Field: field})
}
