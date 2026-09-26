// Package port declares the boundary of the hexagon: what the application offers
// (UserService) and what it needs (UserRepository, PasswordHasher, Clock).
package port

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/user-service/internal/domain"
)

type Clock func() time.Time

type UserService interface {
	Register(ctx context.Context, cmd CreateUser) (domain.User, error)
	Get(ctx context.Context, id uuid.UUID) (domain.User, error)
	List(ctx context.Context, q ListQuery) (Page, error)
	Update(ctx context.Context, cmd UpdateUser) (domain.User, error)
	Delete(ctx context.Context, id uuid.UUID) error
	VerifyCredentials(ctx context.Context, email, password string) (domain.User, error)
}

type CreateUser struct {
	Email    string
	Name     string
	Password string
}

// UpdateUser has PATCH semantics: a nil field means "leave unchanged".
type UpdateUser struct {
	ID       uuid.UUID
	Email    *string
	Name     *string
	Password *string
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

type Page struct {
	Users []domain.User
	Total int
}

// UserRepository implementations must return domain.ErrUserNotFound when no row
// matches and domain.ErrEmailTaken on a unique e-mail violation.
type UserRepository interface {
	Create(ctx context.Context, u domain.User) error
	Update(ctx context.Context, u domain.User) error
	Delete(ctx context.Context, id uuid.UUID) error
	FindByID(ctx context.Context, id uuid.UUID) (domain.User, error)
	FindByEmail(ctx context.Context, email string) (domain.User, error)
	List(ctx context.Context, q ListQuery) (Page, error)
}

type PasswordHasher interface {
	Hash(plaintext string) (string, error)

	// Compare returns domain.ErrInvalidCredentials on a mismatch, and a real
	// error only when the stored hash is unusable.
	Compare(hash, plaintext string) error
}
