package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/product-service/internal/app"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/domain"
)

// fakeRepo reproduces the guarantees the real repository gives: a refusal when a
// movement would take stock below zero, and ErrSKUTaken on a duplicate.
type fakeRepo struct {
	products  map[uuid.UUID]domain.Product
	movements map[uuid.UUID][]domain.StockMovement
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		products:  make(map[uuid.UUID]domain.Product),
		movements: make(map[uuid.UUID][]domain.StockMovement),
	}
}

func (r *fakeRepo) Create(_ context.Context, p domain.Product) error {
	for _, existing := range r.products {
		if existing.SKU == p.SKU {
			return domain.ErrSKUTaken
		}
	}
	r.products[p.ID] = p
	return nil
}

func (r *fakeRepo) Update(_ context.Context, p domain.Product) error {
	if _, ok := r.products[p.ID]; !ok {
		return domain.ErrProductNotFound
	}
	for id, existing := range r.products {
		if id != p.ID && existing.SKU == p.SKU {
			return domain.ErrSKUTaken
		}
	}
	// Preserve stock: the repository contract says Update never touches it.
	p.Stock = r.products[p.ID].Stock
	r.products[p.ID] = p
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, id uuid.UUID) error {
	if _, ok := r.products[id]; !ok {
		return domain.ErrProductNotFound
	}
	delete(r.products, id)
	return nil
}

func (r *fakeRepo) FindByID(_ context.Context, id uuid.UUID) (domain.Product, error) {
	p, ok := r.products[id]
	if !ok {
		return domain.Product{}, domain.ErrProductNotFound
	}
	return p, nil
}

func (r *fakeRepo) List(_ context.Context, q port.ListQuery) (port.ProductPage, error) {
	all := make([]domain.Product, 0, len(r.products))
	for _, p := range r.products {
		all = append(all, p)
	}
	total := len(all)
	if q.Offset >= total {
		return port.ProductPage{Total: total}, nil
	}
	return port.ProductPage{Products: all[q.Offset:min(q.Offset+q.Limit, total)], Total: total}, nil
}

func (r *fakeRepo) ApplyMovement(_ context.Context, m domain.StockMovement) (domain.StockMovement, error) {
	p, ok := r.products[m.ProductID]
	if !ok {
		return domain.StockMovement{}, domain.ErrProductNotFound
	}

	next := p.Stock + m.Kind.Delta(m.Quantity)
	if next < 0 {
		return domain.StockMovement{}, domain.ErrInsufficientStock
	}

	p.Stock = next
	r.products[m.ProductID] = p

	m.StockAfter = next
	r.movements[m.ProductID] = append(r.movements[m.ProductID], m)
	return m, nil
}

func (r *fakeRepo) Movements(_ context.Context, productID uuid.UUID, q port.ListQuery) (port.MovementPage, error) {
	all := r.movements[productID]
	total := len(all)
	if q.Offset >= total {
		return port.MovementPage{Total: total}, nil
	}
	return port.MovementPage{Movements: all[q.Offset:min(q.Offset+q.Limit, total)], Total: total}, nil
}

func newSUT(t *testing.T) (*app.ProductService, *fakeRepo) {
	t.Helper()
	repo := newFakeRepo()
	clock := func() time.Time { return time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC) }
	return app.NewProductService(repo, clock), repo
}

func seed(t *testing.T, svc *app.ProductService, sku string, stock int) domain.Product {
	t.Helper()

	p, err := svc.Create(context.Background(), port.CreateProduct{
		SKU: sku, Name: "Widget", Stock: stock,
	})
	if err != nil {
		t.Fatalf("seeding product: %v", err)
	}
	return p
}

func TestCreate_NormalizesSKU(t *testing.T) {
	svc, _ := newSUT(t)

	p, err := svc.Create(context.Background(), port.CreateProduct{
		SKU: "  widget-1 ", Name: "  Widget One  ", Stock: 5,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if p.SKU != "WIDGET-1" {
		t.Errorf("SKU = %q, want %q", p.SKU, "WIDGET-1")
	}
	if p.Name != "Widget One" {
		t.Errorf("Name = %q, want trimmed", p.Name)
	}
}

func TestCreate_RejectsDuplicateSKURegardlessOfCase(t *testing.T) {
	svc, _ := newSUT(t)
	seed(t, svc, "WIDGET-1", 5)

	_, err := svc.Create(context.Background(), port.CreateProduct{
		SKU: "widget-1", Name: "Other", Stock: 1,
	})
	if !errors.Is(err, domain.ErrSKUTaken) {
		t.Fatalf("Create() error = %v, want ErrSKUTaken", err)
	}
}

func TestCreate_RejectsInvalidInput(t *testing.T) {
	cases := map[string]port.CreateProduct{
		"empty sku":       {SKU: "", Name: "Widget"},
		"sku with space":  {SKU: "WID GET", Name: "Widget"},
		"sku with symbol": {SKU: "WIDGET!", Name: "Widget"},
		"empty name":      {SKU: "WIDGET-1", Name: "  "},
		"negative stock":  {SKU: "WIDGET-1", Name: "Widget", Stock: -1},
	}

	for name, cmd := range cases {
		t.Run(name, func(t *testing.T) {
			svc, repo := newSUT(t)

			if _, err := svc.Create(context.Background(), cmd); err == nil {
				t.Fatal("Create() error = nil, want a validation error")
			} else if _, ok := domain.AsValidationError(err); !ok {
				t.Fatalf("Create() error = %v, want *domain.ValidationError", err)
			}
			if len(repo.products) != 0 {
				t.Errorf("repo holds %d products, want 0", len(repo.products))
			}
		})
	}
}

func TestRecordMovement_InAndOutAdjustStock(t *testing.T) {
	svc, _ := newSUT(t)
	p := seed(t, svc, "WIDGET-1", 10)
	ctx := context.Background()
	actor := uuid.New()

	in, err := svc.RecordMovement(ctx, port.RecordMovement{
		ProductID: p.ID, ActorID: actor, Kind: "in", Quantity: 5,
	})
	if err != nil {
		t.Fatalf("RecordMovement(in) error = %v", err)
	}
	if in.StockAfter != 15 {
		t.Errorf("StockAfter = %d, want 15", in.StockAfter)
	}

	out, err := svc.RecordMovement(ctx, port.RecordMovement{
		ProductID: p.ID, ActorID: actor, Kind: "OUT", Quantity: 3,
	})
	if err != nil {
		t.Fatalf("RecordMovement(out) error = %v", err)
	}
	if out.StockAfter != 12 {
		t.Errorf("StockAfter = %d, want 12", out.StockAfter)
	}
	if out.ActorID != actor {
		t.Errorf("ActorID = %v, want %v", out.ActorID, actor)
	}
}

func TestRecordMovement_RefusesToOversell(t *testing.T) {
	svc, repo := newSUT(t)
	p := seed(t, svc, "WIDGET-1", 3)

	_, err := svc.RecordMovement(context.Background(), port.RecordMovement{
		ProductID: p.ID, ActorID: uuid.New(), Kind: "out", Quantity: 4,
	})
	if !errors.Is(err, domain.ErrInsufficientStock) {
		t.Fatalf("RecordMovement() error = %v, want ErrInsufficientStock", err)
	}

	// The rejected movement must leave no trace.
	if got := repo.products[p.ID].Stock; got != 3 {
		t.Errorf("stock = %d, want it unchanged at 3", got)
	}
	if len(repo.movements[p.ID]) != 0 {
		t.Errorf("%d movements recorded, want 0", len(repo.movements[p.ID]))
	}
}

func TestRecordMovement_RejectsBadInput(t *testing.T) {
	cases := map[string]port.RecordMovement{
		"unknown kind":      {Kind: "sideways", Quantity: 1},
		"zero quantity":     {Kind: "in", Quantity: 0},
		"negative quantity": {Kind: "in", Quantity: -5},
	}

	for name, cmd := range cases {
		t.Run(name, func(t *testing.T) {
			svc, _ := newSUT(t)
			p := seed(t, svc, "WIDGET-1", 10)
			cmd.ProductID = p.ID
			cmd.ActorID = uuid.New()

			if _, err := svc.RecordMovement(context.Background(), cmd); err == nil {
				t.Fatal("RecordMovement() error = nil, want a validation error")
			} else if _, ok := domain.AsValidationError(err); !ok {
				t.Fatalf("RecordMovement() error = %v, want *domain.ValidationError", err)
			}
		})
	}
}

func TestRecordMovement_ReportsMissingProduct(t *testing.T) {
	svc, _ := newSUT(t)

	_, err := svc.RecordMovement(context.Background(), port.RecordMovement{
		ProductID: uuid.New(), ActorID: uuid.New(), Kind: "in", Quantity: 1,
	})
	if !errors.Is(err, domain.ErrProductNotFound) {
		t.Fatalf("RecordMovement() error = %v, want ErrProductNotFound", err)
	}
}

// Stock has no field on UpdateProduct, so the only way to change it is a movement.
// This test pins that down: it would fail the moment someone adds one.
func TestUpdate_CannotChangeStock(t *testing.T) {
	svc, repo := newSUT(t)
	p := seed(t, svc, "WIDGET-1", 7)

	name := "Renamed"
	updated, err := svc.Update(context.Background(), port.UpdateProduct{ID: p.ID, Name: &name})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if updated.Stock != 7 {
		t.Errorf("Stock = %d, want it untouched at 7", updated.Stock)
	}
	if repo.products[p.ID].Stock != 7 {
		t.Errorf("stored stock = %d, want 7", repo.products[p.ID].Stock)
	}
}

func TestMovements_ReportsMissingProductRatherThanEmptyHistory(t *testing.T) {
	svc, _ := newSUT(t)

	_, err := svc.Movements(context.Background(), uuid.New(), port.ListQuery{})
	if !errors.Is(err, domain.ErrProductNotFound) {
		t.Fatalf("Movements() error = %v, want ErrProductNotFound", err)
	}
}

func TestList_ClampsLimit(t *testing.T) {
	svc, repo := newSUT(t)
	ctx := context.Background()

	for i := range port.MaxPageSize + 5 {
		if err := repo.Create(ctx, domain.Product{
			ID: uuid.New(), SKU: "SKU-" + uuid.NewString(), Name: "Widget",
		}); err != nil {
			t.Fatalf("seeding %d: %v", i, err)
		}
	}

	page, err := svc.List(ctx, port.ListQuery{Limit: 10_000})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(page.Products) != port.MaxPageSize {
		t.Errorf("len(Products) = %d, want %d", len(page.Products), port.MaxPageSize)
	}
}
