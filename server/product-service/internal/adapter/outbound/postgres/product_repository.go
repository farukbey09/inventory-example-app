package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/farukbey09/inventory-example-app/server/product-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/domain"
)

const (
	uniqueViolation = "23505"
	skuUniqueIndex  = "products_sku_key"
)

type ProductRepository struct {
	pool *pgxpool.Pool
}

func NewProductRepository(pool *pgxpool.Pool) *ProductRepository {
	return &ProductRepository{pool: pool}
}

var _ port.ProductRepository = (*ProductRepository)(nil)

const productColumns = `id, sku, name, description, stock, created_at, updated_at`

func (r *ProductRepository) Create(ctx context.Context, p domain.Product) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO products (`+productColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		p.ID, p.SKU, p.Name, p.Description, p.Stock, p.CreatedAt, p.UpdatedAt,
	)
	if err != nil {
		if isDuplicateSKU(err) {
			return domain.ErrSKUTaken
		}
		return fmt.Errorf("insert product: %w", err)
	}
	return nil
}

// Update writes the editable fields. Stock is not among them: it moves only
// through ApplyMovement, so no write path can change it without an audit row.
func (r *ProductRepository) Update(ctx context.Context, p domain.Product) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE products
		   SET sku = $2, name = $3, description = $4, updated_at = $5
		 WHERE id = $1`,
		p.ID, p.SKU, p.Name, p.Description, p.UpdatedAt,
	)
	if err != nil {
		if isDuplicateSKU(err) {
			return domain.ErrSKUTaken
		}
		return fmt.Errorf("update product: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrProductNotFound
	}
	return nil
}

func (r *ProductRepository) Delete(ctx context.Context, id uuid.UUID) error {
	// stock_movements has ON DELETE CASCADE, so the history goes with the product.
	tag, err := r.pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete product: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrProductNotFound
	}
	return nil
}

func (r *ProductRepository) FindByID(ctx context.Context, id uuid.UUID) (domain.Product, error) {
	p, err := scanProduct(r.pool.QueryRow(ctx,
		`SELECT `+productColumns+` FROM products WHERE id = $1`, id,
	))
	if err != nil {
		if noRows(err) {
			return domain.Product{}, domain.ErrProductNotFound
		}
		return domain.Product{}, err
	}
	return p, nil
}

func (r *ProductRepository) List(ctx context.Context, q port.ListQuery) (port.ProductPage, error) {
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM products`).Scan(&total); err != nil {
		return port.ProductPage{}, fmt.Errorf("count products: %w", err)
	}

	rows, err := r.pool.Query(ctx, `
		SELECT `+productColumns+`
		  FROM products
		 ORDER BY created_at DESC, id DESC
		 LIMIT $1 OFFSET $2`,
		q.Limit, q.Offset,
	)
	if err != nil {
		return port.ProductPage{}, fmt.Errorf("list products: %w", err)
	}
	defer rows.Close()

	products := make([]domain.Product, 0, q.Limit)
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return port.ProductPage{}, err
		}
		products = append(products, p)
	}
	if err := rows.Err(); err != nil {
		return port.ProductPage{}, fmt.Errorf("iterate products: %w", err)
	}

	return port.ProductPage{Products: products, Total: total}, nil
}

// ApplyMovement changes stock and records the movement atomically.
//
// The guard is the WHERE clause: `stock + $delta >= 0` makes checking the stock
// and changing it a single statement, so PostgreSQL's row lock serialises
// concurrent movements for us. Reading the stock in Go and writing it back would
// leave a window where twenty parallel "ship one" requests all see enough stock
// and oversell — and no amount of application-side care closes it.
//
// This is also why SELECT ... FOR UPDATE is unnecessary here: a single UPDATE
// already takes the row lock it needs.
func (r *ProductRepository) ApplyMovement(ctx context.Context, m domain.StockMovement) (domain.StockMovement, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.StockMovement{}, fmt.Errorf("begin movement: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	delta := m.Kind.Delta(m.Quantity)

	var stockAfter int
	err = tx.QueryRow(ctx, `
		UPDATE products
		   SET stock = stock + $2, updated_at = $3
		 WHERE id = $1
		   AND stock + $2 >= 0
		RETURNING stock`,
		m.ProductID, delta, m.CreatedAt,
	).Scan(&stockAfter)
	if err != nil {
		if noRows(err) {
			// No row changed for one of two reasons; a follow-up read tells us which,
			// so the caller gets 404 or 409 rather than a generic failure.
			return domain.StockMovement{}, r.explainMissingUpdate(ctx, m.ProductID)
		}
		return domain.StockMovement{}, fmt.Errorf("apply stock change: %w", err)
	}

	m.StockAfter = stockAfter

	_, err = tx.Exec(ctx, `
		INSERT INTO stock_movements
			(id, product_id, kind, quantity, stock_after, note, actor_id, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		m.ID, m.ProductID, string(m.Kind), m.Quantity, m.StockAfter, m.Note, m.ActorID, m.CreatedAt,
	)
	if err != nil {
		return domain.StockMovement{}, fmt.Errorf("insert stock movement: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.StockMovement{}, fmt.Errorf("commit movement: %w", err)
	}
	return m, nil
}

// explainMissingUpdate runs outside the aborted transaction, on the pool, so it
// still works after the failed UPDATE.
func (r *ProductRepository) explainMissingUpdate(ctx context.Context, productID uuid.UUID) error {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM products WHERE id = $1)`, productID,
	).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check product existence: %w", err)
	}
	if !exists {
		return domain.ErrProductNotFound
	}
	return domain.ErrInsufficientStock
}

func (r *ProductRepository) Movements(ctx context.Context, productID uuid.UUID, q port.ListQuery) (port.MovementPage, error) {
	var total int
	err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM stock_movements WHERE product_id = $1`, productID,
	).Scan(&total)
	if err != nil {
		return port.MovementPage{}, fmt.Errorf("count movements: %w", err)
	}

	rows, err := r.pool.Query(ctx, `
		SELECT id, product_id, kind, quantity, stock_after, note, actor_id, created_at
		  FROM stock_movements
		 WHERE product_id = $1
		 ORDER BY created_at DESC, id DESC
		 LIMIT $2 OFFSET $3`,
		productID, q.Limit, q.Offset,
	)
	if err != nil {
		return port.MovementPage{}, fmt.Errorf("list movements: %w", err)
	}
	defer rows.Close()

	movements := make([]domain.StockMovement, 0, q.Limit)
	for rows.Next() {
		var m domain.StockMovement
		var kind string
		if err := rows.Scan(
			&m.ID, &m.ProductID, &kind, &m.Quantity, &m.StockAfter, &m.Note, &m.ActorID, &m.CreatedAt,
		); err != nil {
			return port.MovementPage{}, fmt.Errorf("scan movement: %w", err)
		}
		m.Kind = domain.MovementKind(kind)
		movements = append(movements, m)
	}
	if err := rows.Err(); err != nil {
		return port.MovementPage{}, fmt.Errorf("iterate movements: %w", err)
	}

	return port.MovementPage{Movements: movements, Total: total}, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanProduct(s scanner) (domain.Product, error) {
	var p domain.Product
	err := s.Scan(&p.ID, &p.SKU, &p.Name, &p.Description, &p.Stock, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Product{}, err
		}
		return domain.Product{}, fmt.Errorf("scan product: %w", err)
	}
	return p, nil
}

func isDuplicateSKU(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return pgErr.Code == uniqueViolation && pgErr.ConstraintName == skuUniqueIndex
}
