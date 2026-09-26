// Package app contains the use cases. It depends on domain and port only.
package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/product-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/domain"
)

type ProductService struct {
	repo port.ProductRepository
	now  port.Clock
}

func NewProductService(repo port.ProductRepository, now port.Clock) *ProductService {
	return &ProductService{repo: repo, now: now}
}

func (s *ProductService) Create(ctx context.Context, cmd port.CreateProduct) (domain.Product, error) {
	product, err := domain.NewProduct(cmd.SKU, cmd.Name, cmd.Description, cmd.Stock, s.now())
	if err != nil {
		return domain.Product{}, err
	}

	if err := s.repo.Create(ctx, product); err != nil {
		return domain.Product{}, err
	}
	return product, nil
}

func (s *ProductService) Get(ctx context.Context, id uuid.UUID) (domain.Product, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *ProductService) List(ctx context.Context, q port.ListQuery) (port.ProductPage, error) {
	return s.repo.List(ctx, q.Normalized())
}

func (s *ProductService) Update(ctx context.Context, cmd port.UpdateProduct) (domain.Product, error) {
	product, err := s.repo.FindByID(ctx, cmd.ID)
	if err != nil {
		return domain.Product{}, err
	}

	now := s.now()

	if cmd.Name != nil {
		if err := product.Rename(*cmd.Name, now); err != nil {
			return domain.Product{}, err
		}
	}
	if cmd.SKU != nil {
		if err := product.ChangeSKU(*cmd.SKU, now); err != nil {
			return domain.Product{}, err
		}
	}
	if cmd.Description != nil {
		if err := product.Describe(*cmd.Description, now); err != nil {
			return domain.Product{}, err
		}
	}

	if err := s.repo.Update(ctx, product); err != nil {
		return domain.Product{}, err
	}
	return product, nil
}

func (s *ProductService) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repo.Delete(ctx, id)
}

// RecordMovement validates the request and hands it to the repository, which is
// where atomicity lives. There is deliberately no "read the product, check the
// stock, then write" here: that logic cannot be made safe outside the database.
func (s *ProductService) RecordMovement(ctx context.Context, cmd port.RecordMovement) (domain.StockMovement, error) {
	kind, err := domain.ParseMovementKind(cmd.Kind)
	if err != nil {
		return domain.StockMovement{}, err
	}

	movement, err := domain.NewStockMovement(
		cmd.ProductID, cmd.ActorID, kind, cmd.Quantity, cmd.Note, s.now(),
	)
	if err != nil {
		return domain.StockMovement{}, err
	}

	return s.repo.ApplyMovement(ctx, movement)
}

func (s *ProductService) Movements(ctx context.Context, productID uuid.UUID, q port.ListQuery) (port.MovementPage, error) {
	// Fail early with a clear 404 rather than returning an empty history for a
	// product that does not exist.
	if _, err := s.repo.FindByID(ctx, productID); err != nil {
		return port.MovementPage{}, err
	}
	return s.repo.Movements(ctx, productID, q.Normalized())
}
