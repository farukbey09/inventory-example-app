// Package app contains the use cases. It depends on domain and port only.
package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/domain"
)

const minPasswordLen = 10

type AuthService struct {
	users  port.UserDirectory
	tokens port.TokenIssuer
}

func NewAuthService(users port.UserDirectory, tokens port.TokenIssuer) *AuthService {
	return &AuthService{users: users, tokens: tokens}
}

// Register creates the account in user-service and signs the caller in, so the
// frontend does not have to POST twice.
func (s *AuthService) Register(ctx context.Context, cmd port.Register) (port.Session, error) {
	if strings.TrimSpace(cmd.Email) == "" {
		return port.Session{}, &domain.ValidationError{Field: "email", Msg: "email is required"}
	}
	if strings.TrimSpace(cmd.Name) == "" {
		return port.Session{}, &domain.ValidationError{Field: "name", Msg: "name is required"}
	}
	// A cheap length check only: user-service owns the real password policy, and
	// duplicating it here would let the two drift apart.
	if len(cmd.Password) < minPasswordLen {
		return port.Session{}, &domain.ValidationError{
			Field: "password",
			Msg:   fmt.Sprintf("password must be at least %d characters", minPasswordLen),
		}
	}

	identity, err := s.users.Create(ctx, cmd)
	if err != nil {
		return port.Session{}, err
	}
	return s.newSession(identity)
}

func (s *AuthService) Login(ctx context.Context, creds domain.Credentials) (port.Session, error) {
	if err := creds.Validate(); err != nil {
		return port.Session{}, err
	}

	identity, err := s.users.Verify(ctx, creds)
	if err != nil {
		return port.Session{}, err
	}
	return s.newSession(identity)
}

func (s *AuthService) Authenticate(_ context.Context, rawToken string) (domain.Identity, error) {
	return s.tokens.Parse(rawToken)
}

func (s *AuthService) newSession(identity domain.Identity) (port.Session, error) {
	token, err := s.tokens.Issue(identity)
	if err != nil {
		return port.Session{}, fmt.Errorf("issue token: %w", err)
	}
	return port.Session{Identity: identity, Token: token}, nil
}
