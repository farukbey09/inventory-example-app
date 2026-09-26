package http

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gofiber/fiber/v3"

	"github.com/farukbey09/inventory-example-app/server/user-service/internal/domain"
)

type errorResponse struct {
	Error string `json:"error"`
	Field string `json:"field,omitempty"`
}

// apiError is a transport-level failure: a malformed body, an unparseable id.
type apiError struct {
	status int
	msg    string
	field  string
}

func (e *apiError) Error() string { return e.msg }

func badRequest(msg, field string) error {
	return &apiError{status: http.StatusBadRequest, msg: msg, field: field}
}

// handleError is the only place in the service that maps an error to a status
// code. Wired in twice (see router.go): as the mapping middleware, and as
// fiber.Config.ErrorHandler for anything that escapes it.
func handleError(log *slog.Logger) func(fiber.Ctx, error) error {
	return func(c fiber.Ctx, err error) error {
		switch {
		case errors.Is(err, domain.ErrUserNotFound):
			return respondError(c, http.StatusNotFound, "user not found", "")

		case errors.Is(err, domain.ErrEmailTaken):
			return respondError(c, http.StatusConflict, "email already registered", "email")

		case errors.Is(err, domain.ErrInvalidCredentials):
			return respondError(c, http.StatusUnauthorized, "invalid credentials", "")
		}

		if ve, ok := domain.AsValidationError(err); ok {
			return respondError(c, http.StatusUnprocessableEntity, ve.Msg, ve.Field)
		}

		var ae *apiError
		if errors.As(err, &ae) {
			return respondError(c, ae.status, ae.msg, ae.field)
		}

		// Fiber raises these itself: unmatched route (404), wrong method (405),
		// body past BodyLimit (413).
		var fe *fiber.Error
		if errors.As(err, &fe) {
			return respondError(c, fe.Code, fe.Message, "")
		}

		// Unrecognised errors are ours, not the caller's: log the wrap chain, send
		// a generic message so SQL text never reaches the wire.
		log.Error("unhandled error",
			slog.String("error", err.Error()),
			slog.String("path", c.Path()),
			slog.String("request_id", requestID(c)),
		)
		return respondError(c, http.StatusInternalServerError, "internal server error", "")
	}
}

func respondError(c fiber.Ctx, status int, msg, field string) error {
	return c.Status(status).JSON(errorResponse{Error: msg, Field: field})
}
