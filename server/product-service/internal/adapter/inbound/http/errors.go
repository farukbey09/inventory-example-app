package http

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gofiber/fiber/v3"

	"github.com/farukbey09/inventory-example-app/server/product-service/internal/domain"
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

func handleError(log *slog.Logger) func(fiber.Ctx, error) error {
	return func(c fiber.Ctx, err error) error {
		switch {
		case errors.Is(err, domain.ErrProductNotFound):
			return respondError(c, http.StatusNotFound, "product not found", "")

		case errors.Is(err, domain.ErrSKUTaken):
			return respondError(c, http.StatusConflict, "sku already exists", "sku")

		case errors.Is(err, domain.ErrInsufficientStock):
			// 409, not 422: the request was valid, the stock just is not there.
			return respondError(c, http.StatusConflict, "insufficient stock", "quantity")

		case errors.Is(err, domain.ErrMissingToken):
			return unauthorized(c, "authorization header is missing")

		case errors.Is(err, domain.ErrMalformedToken):
			return unauthorized(c, "authorization header is malformed")

		case errors.Is(err, domain.ErrExpiredToken):
			return unauthorized(c, "token has expired")

		case errors.Is(err, domain.ErrInvalidToken):
			return unauthorized(c, "token is invalid")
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

func unauthorized(c fiber.Ctx, msg string) error {
	c.Set("WWW-Authenticate", `Bearer realm="product-service"`)
	return respondError(c, http.StatusUnauthorized, msg, "")
}

func respondError(c fiber.Ctx, status int, msg, field string) error {
	return c.Status(status).JSON(errorResponse{Error: msg, Field: field})
}
