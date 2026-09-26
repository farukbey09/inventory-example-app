package domain

import (
	"net/mail"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

type User struct {
	ID           uuid.UUID
	Email        string
	Name         string
	PasswordHash string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

const (
	minPasswordLen = 10
	maxPasswordLen = 128
	maxNameLen     = 120
)

func NewUser(email, name, passwordHash string, now time.Time) (User, error) {
	normalizedEmail, err := NormalizeEmail(email)
	if err != nil {
		return User{}, err
	}
	normalizedName, err := normalizeName(name)
	if err != nil {
		return User{}, err
	}
	if passwordHash == "" {
		return User{}, &ValidationError{Field: "password", Msg: "password hash is required"}
	}

	return User{
		ID:           uuid.New(),
		Email:        normalizedEmail,
		Name:         normalizedName,
		PasswordHash: passwordHash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}, nil
}

func (u *User) Rename(name string, now time.Time) error {
	normalized, err := normalizeName(name)
	if err != nil {
		return err
	}
	u.Name = normalized
	u.UpdatedAt = now
	return nil
}

func (u *User) ChangeEmail(email string, now time.Time) error {
	normalized, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	u.Email = normalized
	u.UpdatedAt = now
	return nil
}

func (u *User) SetPasswordHash(hash string, now time.Time) error {
	if hash == "" {
		return &ValidationError{Field: "password", Msg: "password hash is required"}
	}
	u.PasswordHash = hash
	u.UpdatedAt = now
	return nil
}

// NormalizeEmail lower-cases and trims the address so the unique index on email
// is meaningful.
func NormalizeEmail(email string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(email))
	if trimmed == "" {
		return "", &ValidationError{Field: "email", Msg: "email is required"}
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address != trimmed {
		return "", &ValidationError{Field: "email", Msg: "email is not a valid address"}
	}
	return trimmed, nil
}

func ValidatePassword(password string) error {
	if len(password) < minPasswordLen {
		return &ValidationError{Field: "password", Msg: "password must be at least 10 characters"}
	}
	// bcrypt truncates past 72 bytes; reject long input instead of silently cutting it.
	if len(password) > maxPasswordLen {
		return &ValidationError{Field: "password", Msg: "password must be at most 128 characters"}
	}

	var hasLetter, hasDigit bool
	for _, r := range password {
		switch {
		case unicode.IsLetter(r):
			hasLetter = true
		case unicode.IsDigit(r):
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return &ValidationError{Field: "password", Msg: "password must contain both letters and digits"}
	}
	return nil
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
