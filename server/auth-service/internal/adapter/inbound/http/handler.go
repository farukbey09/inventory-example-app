package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"

	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/domain"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/tracing"
)

type ReadinessCheck func(ctx context.Context) error

type Handler struct {
	svc   port.AuthService
	ready ReadinessCheck
	now   port.Clock
	log   *slog.Logger
}

func NewHandler(svc port.AuthService, ready ReadinessCheck, now port.Clock, log *slog.Logger) *Handler {
	return &Handler{svc: svc, ready: ready, now: now, log: log}
}

func (h *Handler) register(c fiber.Ctx) error {
	req, err := decodeJSON[registerRequest](c)
	if err != nil {
		return err
	}

	session, err := h.svc.Register(requestContext(c), req.toCommand())
	if err != nil {
		return err
	}
	return c.Status(http.StatusCreated).JSON(toSessionResponse(session, h.now()))
}

func (h *Handler) login(c fiber.Ctx) error {
	req, err := decodeJSON[loginRequest](c)
	if err != nil {
		return err
	}

	session, err := h.svc.Login(requestContext(c), req.toCredentials())
	if err != nil {
		return err
	}
	return c.JSON(toSessionResponse(session, h.now()))
}

// me lets the frontend confirm a stored token is still valid without a round trip
// to user-service.
func (h *Handler) me(c fiber.Ctx) error {
	token, err := domain.BearerToken(c.Get(fiber.HeaderAuthorization))
	if err != nil {
		return err
	}

	identity, err := h.svc.Authenticate(requestContext(c), token)
	if err != nil {
		return err
	}
	return c.JSON(toIdentityResponse(identity))
}

func (h *Handler) liveness(c fiber.Ctx) error {
	return c.JSON(fiber.Map{"status": "ok"})
}

// readiness checks that user-service is reachable, because without it this service
// cannot sign anyone in.
func (h *Handler) readiness(c fiber.Ctx) error {
	if err := h.ready(requestContext(c)); err != nil {
		h.log.Warn("readiness check failed", slog.String("error", err.Error()))
		return c.Status(http.StatusServiceUnavailable).JSON(fiber.Map{
			"status": "unavailable",
			"reason": "user-service unreachable",
		})
	}
	return c.JSON(fiber.Map{"status": "ready"})
}

// requestContext carries the correlation id into the outbound call, so both
// services log the same id for one user action.
func requestContext(c fiber.Ctx) context.Context {
	return tracing.WithRequestID(c.RequestCtx(), requestID(c))
}

// decodeJSON is hand-rolled rather than c.Bind().JSON() because Bind accepts
// unknown fields. Body size is bounded by fiber.Config.BodyLimit.
func decodeJSON[T any](c fiber.Ctx) (T, error) {
	var v T

	dec := json.NewDecoder(bytes.NewReader(c.Body()))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&v); err != nil {
		if errors.Is(err, io.EOF) {
			return v, badRequest("request body is empty", "")
		}
		return v, badRequest("request body is not valid json", "")
	}

	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return v, badRequest("request body must contain a single json object", "")
	}

	return v, nil
}

func requestID(c fiber.Ctx) string {
	return requestid.FromContext(c)
}
