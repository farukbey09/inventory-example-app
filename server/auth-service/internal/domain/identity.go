// Package domain holds the core model: who a caller is and what a token says.
package domain

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// Identity is a verified user, as reported by user-service. This service never
// stores users or password hashes; it only proves who someone is.
type Identity struct {
	ID    uuid.UUID
	Email string
	Name  string
}

// Token is a signed access token and the moment it stops being valid.
type Token struct {
	Value     string
	ExpiresAt time.Time
}

type Credentials struct {
	Email    string
	Password string
}

func (c Credentials) Validate() error {
	if strings.TrimSpace(c.Email) == "" {
		return &ValidationError{Field: "email", Msg: "email is required"}
	}
	if c.Password == "" {
		return &ValidationError{Field: "password", Msg: "password is required"}
	}
	return nil
}

// BearerToken pulls the token out of an Authorization header value.
func BearerToken(header string) (string, error) {
	const prefix = "Bearer "

	if header == "" {
		return "", ErrMissingToken
	}
	// Case-insensitive: the scheme name is case-insensitive per RFC 7235, and
	// clients do send "bearer".
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", ErrMalformedToken
	}

	token := strings.TrimSpace(header[len(prefix):])
	if token == "" {
		return "", ErrMalformedToken
	}
	return token, nil
}
