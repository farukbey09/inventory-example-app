package domain

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

type MovementKind string

const (
	MovementIn  MovementKind = "in"
	MovementOut MovementKind = "out"
)

func ParseMovementKind(raw string) (MovementKind, error) {
	switch MovementKind(strings.ToLower(strings.TrimSpace(raw))) {
	case MovementIn:
		return MovementIn, nil
	case MovementOut:
		return MovementOut, nil
	default:
		return "", &ValidationError{Field: "kind", Msg: `kind must be "in" or "out"`}
	}
}

// StockMovement is the audit trail: every change to Product.Stock leaves one row,
// so the current stock can always be explained.
type StockMovement struct {
	ID        uuid.UUID
	ProductID uuid.UUID
	Kind      MovementKind
	Quantity  int

	// StockAfter is the stock level the movement produced. Storing it makes the
	// history readable without replaying every earlier row.
	StockAfter int

	Note string

	// ActorID is the user from the bearer token, so a movement is attributable.
	ActorID uuid.UUID

	CreatedAt time.Time
}

// Delta is the signed change this movement applies to stock.
func (k MovementKind) Delta(quantity int) int {
	if k == MovementOut {
		return -quantity
	}
	return quantity
}

func NewStockMovement(productID, actorID uuid.UUID, kind MovementKind, quantity int, note string, now time.Time) (StockMovement, error) {
	if quantity <= 0 {
		return StockMovement{}, &ValidationError{Field: "quantity", Msg: "quantity must be positive"}
	}
	if quantity > maxQuantity {
		return StockMovement{}, &ValidationError{Field: "quantity", Msg: "quantity is unrealistically large"}
	}
	if len([]rune(note)) > maxNoteLen {
		return StockMovement{}, &ValidationError{Field: "note", Msg: "note is too long"}
	}

	return StockMovement{
		ID:        uuid.New(),
		ProductID: productID,
		ActorID:   actorID,
		Kind:      kind,
		Quantity:  quantity,
		Note:      strings.TrimSpace(note),
		CreatedAt: now,
	}, nil
}
