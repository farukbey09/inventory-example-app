// Package http exposes the use cases over HTTP with Fiber.
package http

import (
	"time"

	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/product-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/domain"
)

type productResponse struct {
	ID          uuid.UUID `json:"id"`
	SKU         string    `json:"sku"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Stock       int       `json:"stock"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func toProductResponse(p domain.Product) productResponse {
	return productResponse{
		ID:          p.ID,
		SKU:         p.SKU,
		Name:        p.Name,
		Description: p.Description,
		Stock:       p.Stock,
		CreatedAt:   p.CreatedAt,
		UpdatedAt:   p.UpdatedAt,
	}
}

type productListResponse struct {
	Items  []productResponse `json:"items"`
	Total  int               `json:"total"`
	Limit  int               `json:"limit"`
	Offset int               `json:"offset"`
}

func toProductListResponse(p port.ProductPage, q port.ListQuery) productListResponse {
	items := make([]productResponse, 0, len(p.Products))
	for _, product := range p.Products {
		items = append(items, toProductResponse(product))
	}
	return productListResponse{Items: items, Total: p.Total, Limit: q.Limit, Offset: q.Offset}
}

type createProductRequest struct {
	SKU         string `json:"sku"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Stock       int    `json:"stock"`
}

func (r createProductRequest) toCommand() port.CreateProduct {
	return port.CreateProduct{SKU: r.SKU, Name: r.Name, Description: r.Description, Stock: r.Stock}
}

// updateProductRequest uses pointers to tell "field omitted" from "field set to
// empty". Stock is absent: it changes only through a movement.
type updateProductRequest struct {
	SKU         *string `json:"sku"`
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

func (r updateProductRequest) toCommand(id uuid.UUID) port.UpdateProduct {
	return port.UpdateProduct{ID: id, SKU: r.SKU, Name: r.Name, Description: r.Description}
}

type movementRequest struct {
	Kind     string `json:"kind"`
	Quantity int    `json:"quantity"`
	Note     string `json:"note"`
}

type movementResponse struct {
	ID         uuid.UUID `json:"id"`
	ProductID  uuid.UUID `json:"product_id"`
	Kind       string    `json:"kind"`
	Quantity   int       `json:"quantity"`
	StockAfter int       `json:"stock_after"`
	Note       string    `json:"note"`
	ActorID    uuid.UUID `json:"actor_id"`
	CreatedAt  time.Time `json:"created_at"`
}

func toMovementResponse(m domain.StockMovement) movementResponse {
	return movementResponse{
		ID:         m.ID,
		ProductID:  m.ProductID,
		Kind:       string(m.Kind),
		Quantity:   m.Quantity,
		StockAfter: m.StockAfter,
		Note:       m.Note,
		ActorID:    m.ActorID,
		CreatedAt:  m.CreatedAt,
	}
}

type movementListResponse struct {
	Items  []movementResponse `json:"items"`
	Total  int                `json:"total"`
	Limit  int                `json:"limit"`
	Offset int                `json:"offset"`
}

func toMovementListResponse(p port.MovementPage, q port.ListQuery) movementListResponse {
	items := make([]movementResponse, 0, len(p.Movements))
	for _, m := range p.Movements {
		items = append(items, toMovementResponse(m))
	}
	return movementListResponse{Items: items, Total: p.Total, Limit: q.Limit, Offset: q.Offset}
}
