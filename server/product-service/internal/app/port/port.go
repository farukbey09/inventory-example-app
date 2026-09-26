// Package port declares the hexagon's boundary.
package port

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/product-service/internal/domain"
)

type Clock func() time.Time

type ProductService interface {
	Create(ctx context.Context, cmd CreateProduct) (domain.Product, error)
	Get(ctx context.Context, id uuid.UUID) (domain.Product, error)
	List(ctx context.Context, q ListQuery) (ProductPage, error)
	Update(ctx context.Context, cmd UpdateProduct) (domain.Product, error)
	Delete(ctx context.Context, id uuid.UUID) error

	// RecordMovement applies a stock change and returns it with the resulting
	// stock level.
	RecordMovement(ctx context.Context, cmd RecordMovement) (domain.StockMovement, error)
	Movements(ctx context.Context, productID uuid.UUID, q ListQuery) (MovementPage, error)
}

type CreateProduct struct {
	SKU         string
	Name        string
	Description string
	Stock       int
}

// UpdateProduct has PATCH semantics: a nil field means "leave unchanged". Stock is
// absent on purpose — it only changes through a movement, so the audit trail
// cannot be bypassed.
type UpdateProduct struct {
	ID          uuid.UUID
	SKU         *string
	Name        *string
	Description *string
}

type RecordMovement struct {
	ProductID uuid.UUID
	ActorID   uuid.UUID
	Kind      string
	Quantity  int
	Note      string
}

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

type ListQuery struct {
	Limit  int
	Offset int
}

func (q ListQuery) Normalized() ListQuery {
	if q.Limit <= 0 {
		q.Limit = DefaultPageSize
	}
	if q.Limit > MaxPageSize {
		q.Limit = MaxPageSize
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return q
}

type ProductPage struct {
	Products []domain.Product
	Total    int
}

type MovementPage struct {
	Movements []domain.StockMovement
	Total     int
}

// ProductRepository implementations must return domain.ErrProductNotFound,
// domain.ErrSKUTaken and domain.ErrInsufficientStock as appropriate.
type ProductRepository interface {
	Create(ctx context.Context, p domain.Product) error
	Update(ctx context.Context, p domain.Product) error
	Delete(ctx context.Context, id uuid.UUID) error
	FindByID(ctx context.Context, id uuid.UUID) (domain.Product, error)
	List(ctx context.Context, q ListQuery) (ProductPage, error)

	// ApplyMovement must change stock and insert the movement atomically, and must
	// refuse a change that would take stock below zero. The check and the write
	// have to happen in one step: a read followed by a write leaves a window in
	// which two concurrent movements both see enough stock.
	ApplyMovement(ctx context.Context, m domain.StockMovement) (domain.StockMovement, error)

	Movements(ctx context.Context, productID uuid.UUID, q ListQuery) (MovementPage, error)
}

// TokenVerifier validates the bearer token minted by auth-service. Keeping it a
// port means this service shares a secret with auth-service but no code.
type TokenVerifier interface {
	Verify(rawToken string) (domain.Actor, error)
}
