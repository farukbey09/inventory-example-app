// Package jwt implements port.TokenIssuer with HS256.
package jwt

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/domain"
)

// MinSecretLen matches HS256's 256-bit block: a shorter secret weakens the
// signature regardless of how the rest is configured.
const MinSecretLen = 32

type claims struct {
	jwt.RegisteredClaims
	Email string `json:"email"`
	Name  string `json:"name"`
}

type Issuer struct {
	secret   []byte
	ttl      time.Duration
	issuer   string
	audience string
	now      port.Clock
}

type Options struct {
	Secret   string
	TTL      time.Duration
	Issuer   string
	Audience string
	Now      port.Clock
}

func NewIssuer(opts Options) (*Issuer, error) {
	if len(opts.Secret) < MinSecretLen {
		return nil, fmt.Errorf("jwt secret must be at least %d bytes", MinSecretLen)
	}
	if opts.TTL <= 0 {
		return nil, errors.New("jwt ttl must be positive")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}

	return &Issuer{
		secret:   []byte(opts.Secret),
		ttl:      opts.TTL,
		issuer:   opts.Issuer,
		audience: opts.Audience,
		now:      opts.Now,
	}, nil
}

var _ port.TokenIssuer = (*Issuer)(nil)

func (i *Issuer) Issue(identity domain.Identity) (domain.Token, error) {
	issuedAt := i.now()
	expiresAt := issuedAt.Add(i.ttl)

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   identity.ID.String(),
			Issuer:    i.issuer,
			Audience:  jwt.ClaimStrings{i.audience},
			IssuedAt:  jwt.NewNumericDate(issuedAt),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			// A unique id per token, so a future revocation list has something to
			// key on.
			ID: uuid.NewString(),
		},
		Email: identity.Email,
		Name:  identity.Name,
	})

	signed, err := token.SignedString(i.secret)
	if err != nil {
		return domain.Token{}, fmt.Errorf("sign token: %w", err)
	}

	return domain.Token{Value: signed, ExpiresAt: expiresAt}, nil
}

func (i *Issuer) Parse(rawToken string) (domain.Identity, error) {
	var parsed claims

	_, err := jwt.ParseWithClaims(rawToken, &parsed,
		func(*jwt.Token) (any, error) { return i.secret, nil },
		// Pinning the method is the defence against algorithm confusion: without
		// it, a token forged with alg=none or alg=RS256 would be handed to our
		// HMAC key and could verify.
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(i.issuer),
		jwt.WithAudience(i.audience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(i.now),
	)
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return domain.Identity{}, domain.ErrExpiredToken
		}
		return domain.Identity{}, domain.ErrInvalidToken
	}

	id, err := uuid.Parse(parsed.Subject)
	if err != nil {
		return domain.Identity{}, domain.ErrInvalidToken
	}

	return domain.Identity{ID: id, Email: parsed.Email, Name: parsed.Name}, nil
}
