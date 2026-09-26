package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/user-service/internal/app/port"
)

type ReadinessCheck func(ctx context.Context) error

type Handler struct {
	svc   port.UserService
	ready ReadinessCheck
	log   *slog.Logger
}

func NewHandler(svc port.UserService, ready ReadinessCheck, log *slog.Logger) *Handler {
	return &Handler{svc: svc, ready: ready, log: log}
}

// Handlers return their errors instead of writing them; handleError converts.

func (h *Handler) create(c fiber.Ctx) error {
	req, err := decodeJSON[createUserRequest](c)
	if err != nil {
		return err
	}

	user, err := h.svc.Register(requestContext(c), req.toCommand())
	if err != nil {
		return err
	}

	c.Set("Location", "/users/"+user.ID.String())
	return c.Status(http.StatusCreated).JSON(toUserResponse(user))
}

func (h *Handler) list(c fiber.Ctx) error {
	q, err := parseListQuery(c)
	if err != nil {
		return err
	}

	page, err := h.svc.List(requestContext(c), q)
	if err != nil {
		return err
	}

	// Echo the limit actually applied, not the one requested.
	return c.JSON(toListResponse(page, q.Normalized()))
}

func (h *Handler) get(c fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}

	user, err := h.svc.Get(requestContext(c), id)
	if err != nil {
		return err
	}
	return c.JSON(toUserResponse(user))
}

func (h *Handler) update(c fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	req, err := decodeJSON[updateUserRequest](c)
	if err != nil {
		return err
	}

	user, err := h.svc.Update(requestContext(c), req.toCommand(id))
	if err != nil {
		return err
	}
	return c.JSON(toUserResponse(user))
}

func (h *Handler) delete(c fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}

	if err := h.svc.Delete(requestContext(c), id); err != nil {
		return err
	}
	return c.SendStatus(http.StatusNoContent)
}

// verifyCredentials sits under /internal because only auth-service calls it: the
// Ingress exposes /users but not /internal.
func (h *Handler) verifyCredentials(c fiber.Ctx) error {
	req, err := decodeJSON[verifyCredentialsRequest](c)
	if err != nil {
		return err
	}

	user, err := h.svc.VerifyCredentials(requestContext(c), req.Email, req.Password)
	if err != nil {
		return err
	}
	return c.JSON(toVerifyResponse(user))
}

// liveness checks nothing on purpose. A liveness probe that touched the database
// would restart healthy pods whenever Postgres blinked.
func (h *Handler) liveness(c fiber.Ctx) error {
	return c.JSON(fiber.Map{"status": "ok"})
}

// readiness does check the database: a pod that cannot reach Postgres should leave
// the Service endpoints, not be restarted.
func (h *Handler) readiness(c fiber.Ctx) error {
	if err := h.ready(requestContext(c)); err != nil {
		h.log.Warn("readiness check failed", slog.String("error", err.Error()))
		return c.Status(http.StatusServiceUnavailable).JSON(fiber.Map{
			"status": "unavailable",
			"reason": "database unreachable",
		})
	}
	return c.JSON(fiber.Map{"status": "ready"})
}

// requestContext returns fasthttp's request context, which is cancelled when the
// connection drops. It is pooled and reused, so it must not outlive the handler.
func requestContext(c fiber.Ctx) context.Context {
	return c.RequestCtx()
}

func pathID(c fiber.Ctx) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return uuid.Nil, badRequest("id must be a uuid", "id")
	}
	return id, nil
}

// decodeJSON is hand-rolled rather than c.Bind().JSON() because Bind accepts
// unknown fields: a typo like {"nmae": "..."} would silently create an empty name.
// Body size is already bounded by fiber.Config.BodyLimit.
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

func parseListQuery(c fiber.Ctx) (port.ListQuery, error) {
	var q port.ListQuery

	if raw := c.Query("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return q, badRequest("limit must be a non-negative integer", "limit")
		}
		q.Limit = n
	}
	if raw := c.Query("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return q, badRequest("offset must be a non-negative integer", "offset")
		}
		q.Offset = n
	}
	return q, nil
}

func requestID(c fiber.Ctx) string {
	return requestid.FromContext(c)
}
