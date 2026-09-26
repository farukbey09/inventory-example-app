// Package http exposes the use cases over HTTP with Fiber.
package http

import (
	"time"

	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/domain"
)

type registerRequest struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (r registerRequest) toCommand() port.Register {
	return port.Register{Email: r.Email, Name: r.Name, Password: r.Password}
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (r loginRequest) toCredentials() domain.Credentials {
	return domain.Credentials{Email: r.Email, Password: r.Password}
}

type identityResponse struct {
	ID    uuid.UUID `json:"id"`
	Email string    `json:"email"`
	Name  string    `json:"name"`
}

// sessionResponse carries the token and its expiry so the frontend can refresh
// before it lapses instead of discovering the 401 mid-action.
type sessionResponse struct {
	AccessToken string           `json:"access_token"`
	TokenType   string           `json:"token_type"`
	ExpiresAt   time.Time        `json:"expires_at"`
	ExpiresIn   int              `json:"expires_in"`
	User        identityResponse `json:"user"`
}

func toSessionResponse(s port.Session, now time.Time) sessionResponse {
	return sessionResponse{
		AccessToken: s.Token.Value,
		TokenType:   "Bearer",
		ExpiresAt:   s.Token.ExpiresAt,
		ExpiresIn:   int(s.Token.ExpiresAt.Sub(now).Seconds()),
		User:        toIdentityResponse(s.Identity),
	}
}

func toIdentityResponse(i domain.Identity) identityResponse {
	return identityResponse{ID: i.ID, Email: i.Email, Name: i.Name}
}
