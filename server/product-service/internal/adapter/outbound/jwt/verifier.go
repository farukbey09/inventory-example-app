// Package jwt implements port.TokenVerifier for the HS256 tokens auth-service
// mints. This service verifies but never issues, so it needs no TTL and no
// signing path.
package jwt

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/product-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/product-service/internal/domain"
)

const MinSecretLen = 32

type claims struct {
	jwt.RegisteredClaims
	Email string `json:"email"`
	Name  string `json:"name"`
}

type Verifier struct {
	secret   []byte
	issuer   string
	audience string
	now      port.Clock
}

type Options struct {
	Secret   string
	Issuer   string
	Audience string
	Now      port.Clock
}

func NewVerifier(opts Options) (*Verifier, error) {
	if len(opts.Secret) < MinSecretLen {
		return nil, fmt.Errorf("jwt secret must be at least %d bytes", MinSecretLen)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}

	return &Verifier{
		secret:   []byte(opts.Secret),
		issuer:   opts.Issuer,
		audience: opts.Audience,
		now:      opts.Now,
	}, nil
}

var _ port.TokenVerifier = (*Verifier)(nil)

func (v *Verifier) Verify(rawToken string) (domain.Actor, error) {
	var parsed claims

	_, err := jwt.ParseWithClaims(rawToken, &parsed,
		func(*jwt.Token) (any, error) { return v.secret, nil },
		// Pinning the method is the defence against algorithm confusion: without it,
		// a token forged with alg=none would be handed to our HMAC key.
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(v.issuer),
		jwt.WithAudience(v.audience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(v.now),
	)
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return domain.Actor{}, domain.ErrExpiredToken
		}
		return domain.Actor{}, domain.ErrInvalidToken
	}

	id, err := uuid.Parse(parsed.Subject)
	if err != nil {
		return domain.Actor{}, domain.ErrInvalidToken
	}

	return domain.Actor{ID: id, Email: parsed.Email, Name: parsed.Name}, nil
}
