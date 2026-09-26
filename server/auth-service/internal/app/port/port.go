// Package port declares the hexagon's boundary: what this service offers
// (AuthService) and what it needs (UserDirectory, TokenIssuer, Clock).
package port

import (
	"context"
	"time"

	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/domain"
)

type Clock func() time.Time

type AuthService interface {
	Register(ctx context.Context, cmd Register) (Session, error)
	Login(ctx context.Context, creds domain.Credentials) (Session, error)

	// Authenticate validates a raw bearer token without calling user-service, so
	// every request does not cost a round trip.
	Authenticate(ctx context.Context, rawToken string) (domain.Identity, error)
}

type Register struct {
	Email    string
	Name     string
	Password string
}

type Session struct {
	Identity domain.Identity
	Token    domain.Token
}

// UserDirectory is user-service seen from here. Implementations map transport
// failures onto domain.ErrDirectoryUnavailable and a rejected sign-in onto
// domain.ErrInvalidCredentials.
type UserDirectory interface {
	Create(ctx context.Context, cmd Register) (domain.Identity, error)
	Verify(ctx context.Context, creds domain.Credentials) (domain.Identity, error)
	Health(ctx context.Context) error
}

type TokenIssuer interface {
	Issue(identity domain.Identity) (domain.Token, error)

	// Parse returns domain.ErrExpiredToken or domain.ErrInvalidToken; it must not
	// accept a token whose signature or algorithm does not match.
	Parse(rawToken string) (domain.Identity, error)
}
