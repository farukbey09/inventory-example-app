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

	"github.com/farukbey09/inventory-example-app/server/product-service/internal/app/port"
)

type ReadinessCheck func(ctx context.Context) error

type Handler struct {
	svc   port.ProductService
	ready ReadinessCheck
	log   *slog.Logger
}

func NewHandler(svc port.ProductService, ready ReadinessCheck, log *slog.Logger) *Handler {
	return &Handler{svc: svc, ready: ready, log: log}
}

func (h *Handler) create(c fiber.Ctx) error {
	req, err := decodeJSON[createProductRequest](c)
	if err != nil {
		return err
	}

	product, err := h.svc.Create(requestContext(c), req.toCommand())
	if err != nil {
		return err
	}

	c.Set("Location", "/products/"+product.ID.String())
	return c.Status(http.StatusCreated).JSON(toProductResponse(product))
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
	return c.JSON(toProductListResponse(page, q.Normalized()))
}

func (h *Handler) get(c fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}

	product, err := h.svc.Get(requestContext(c), id)
	if err != nil {
		return err
	}
	return c.JSON(toProductResponse(product))
}

func (h *Handler) update(c fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	req, err := decodeJSON[updateProductRequest](c)
	if err != nil {
		return err
	}

	product, err := h.svc.Update(requestContext(c), req.toCommand(id))
	if err != nil {
		return err
	}
	return c.JSON(toProductResponse(product))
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

// recordMovement takes the actor from the verified token, not from the body: a
// client must not be able to attribute a stock change to someone else.
func (h *Handler) recordMovement(c fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	actor, err := actorFrom(c)
	if err != nil {
		return err
	}
	req, err := decodeJSON[movementRequest](c)
	if err != nil {
		return err
	}

	movement, err := h.svc.RecordMovement(requestContext(c), port.RecordMovement{
		ProductID: id,
		ActorID:   actor.ID,
		Kind:      req.Kind,
		Quantity:  req.Quantity,
		Note:      req.Note,
	})
	if err != nil {
		return err
	}
	return c.Status(http.StatusCreated).JSON(toMovementResponse(movement))
}

func (h *Handler) movements(c fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	q, err := parseListQuery(c)
	if err != nil {
		return err
	}

	page, err := h.svc.Movements(requestContext(c), id, q)
	if err != nil {
		return err
	}
	return c.JSON(toMovementListResponse(page, q.Normalized()))
}

// liveness checks nothing on purpose: a liveness probe that touched the database
// would restart healthy pods whenever Postgres blinked.
func (h *Handler) liveness(c fiber.Ctx) error {
	return c.JSON(fiber.Map{"status": "ok"})
}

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
// connection drops. It is pooled, so it must not outlive the handler.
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
