// Package domain holds the core model: products and the stock movements that
// change them.
package domain

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	maxNameLen        = 200
	maxDescriptionLen = 2000
	maxSKULen         = 64
	maxQuantity       = 1_000_000
	maxNoteLen        = 500
)

type Product struct {
	ID          uuid.UUID
	SKU         string
	Name        string
	Description string
	Stock       int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func NewProduct(sku, name, description string, stock int, now time.Time) (Product, error) {
	normalizedSKU, err := NormalizeSKU(sku)
	if err != nil {
		return Product{}, err
	}
	normalizedName, err := normalizeName(name)
	if err != nil {
		return Product{}, err
	}
	if err := validateDescription(description); err != nil {
		return Product{}, err
	}
	if stock < 0 {
		return Product{}, &ValidationError{Field: "stock", Msg: "stock cannot be negative"}
	}
	if stock > maxQuantity {
		return Product{}, &ValidationError{Field: "stock", Msg: "stock is unrealistically large"}
	}

	return Product{
		ID:          uuid.New(),
		SKU:         normalizedSKU,
		Name:        normalizedName,
		Description: strings.TrimSpace(description),
		Stock:       stock,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

func (p *Product) Rename(name string, now time.Time) error {
	normalized, err := normalizeName(name)
	if err != nil {
		return err
	}
	p.Name = normalized
	p.UpdatedAt = now
	return nil
}

func (p *Product) ChangeSKU(sku string, now time.Time) error {
	normalized, err := NormalizeSKU(sku)
	if err != nil {
		return err
	}
	p.SKU = normalized
	p.UpdatedAt = now
	return nil
}

func (p *Product) Describe(description string, now time.Time) error {
	if err := validateDescription(description); err != nil {
		return err
	}
	p.Description = strings.TrimSpace(description)
	p.UpdatedAt = now
	return nil
}

// NormalizeSKU upper-cases and trims, so "sku-1" and "SKU-1 " cannot both exist.
func NormalizeSKU(sku string) (string, error) {
	trimmed := strings.ToUpper(strings.TrimSpace(sku))
	if trimmed == "" {
		return "", &ValidationError{Field: "sku", Msg: "sku is required"}
	}
	if len(trimmed) > maxSKULen {
		return "", &ValidationError{Field: "sku", Msg: "sku is too long"}
	}
	for _, r := range trimmed {
		isAllowed := (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_'
		if !isAllowed {
			return "", &ValidationError{
				Field: "sku",
				Msg:   "sku may contain only letters, digits, hyphen and underscore",
			}
		}
	}
	return trimmed, nil
}

func normalizeName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", &ValidationError{Field: "name", Msg: "name is required"}
	}
	if len([]rune(trimmed)) > maxNameLen {
		return "", &ValidationError{Field: "name", Msg: "name is too long"}
	}
	return trimmed, nil
}

func validateDescription(description string) error {
	if len([]rune(description)) > maxDescriptionLen {
		return &ValidationError{Field: "description", Msg: "description is too long"}
	}
	return nil
}
