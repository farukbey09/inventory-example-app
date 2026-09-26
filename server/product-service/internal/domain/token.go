package domain

import (
	"strings"

	"github.com/google/uuid"
)

// Actor is the authenticated caller, taken from the bearer token. This service
// never sees a password and never calls auth-service: the signature is the proof.
type Actor struct {
	ID    uuid.UUID
	Email string
	Name  string
}

func BearerToken(header string) (string, error) {
	const prefix = "Bearer "

	if header == "" {
		return "", ErrMissingToken
	}
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", ErrMalformedToken
	}

	token := strings.TrimSpace(header[len(prefix):])
	if token == "" {
		return "", ErrMalformedToken
	}
	return token, nil
}
