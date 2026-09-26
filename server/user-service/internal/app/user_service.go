// Package app contains the use cases. It depends on domain and port only.
package app

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/user-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/user-service/internal/domain"
)

type UserService struct {
	repo   port.UserRepository
	hasher port.PasswordHasher
	now    port.Clock

	// decoyHash keeps VerifyCredentials' timing constant for unknown e-mails.
	decoyHash func() string
}

func NewUserService(repo port.UserRepository, hasher port.PasswordHasher, now port.Clock) *UserService {
	return &UserService{
		repo:   repo,
		hasher: hasher,
		now:    now,
		decoyHash: sync.OnceValue(func() string {
			h, err := hasher.Hash(uuid.NewString() + uuid.NewString())
			if err != nil {
				return ""
			}
			return h
		}),
	}
}

func (s *UserService) Register(ctx context.Context, cmd port.CreateUser) (domain.User, error) {
	if err := domain.ValidatePassword(cmd.Password); err != nil {
		return domain.User{}, err
	}

	hash, err := s.hasher.Hash(cmd.Password)
	if err != nil {
		return domain.User{}, fmt.Errorf("hash password: %w", err)
	}

	user, err := domain.NewUser(cmd.Email, cmd.Name, hash, s.now())
	if err != nil {
		return domain.User{}, err
	}

	if err := s.repo.Create(ctx, user); err != nil {
		return domain.User{}, err
	}
	return user, nil
}

func (s *UserService) Get(ctx context.Context, id uuid.UUID) (domain.User, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *UserService) List(ctx context.Context, q port.ListQuery) (port.Page, error) {
	return s.repo.List(ctx, q.Normalized())
}

func (s *UserService) Update(ctx context.Context, cmd port.UpdateUser) (domain.User, error) {
	user, err := s.repo.FindByID(ctx, cmd.ID)
	if err != nil {
		return domain.User{}, err
	}

	now := s.now()

	if cmd.Name != nil {
		if err := user.Rename(*cmd.Name, now); err != nil {
			return domain.User{}, err
		}
	}
	if cmd.Email != nil {
		if err := user.ChangeEmail(*cmd.Email, now); err != nil {
			return domain.User{}, err
		}
	}
	if cmd.Password != nil {
		if err := domain.ValidatePassword(*cmd.Password); err != nil {
			return domain.User{}, err
		}
		hash, err := s.hasher.Hash(*cmd.Password)
		if err != nil {
			return domain.User{}, fmt.Errorf("hash password: %w", err)
		}
		if err := user.SetPasswordHash(hash, now); err != nil {
			return domain.User{}, err
		}
	}

	if err := s.repo.Update(ctx, user); err != nil {
		return domain.User{}, err
	}
	return user, nil
}

func (s *UserService) Delete(ctx context.Context, id uuid.UUID) error {
	return s.repo.Delete(ctx, id)
}

// VerifyCredentials backs the internal endpoint auth-service calls. An unknown
// e-mail and a wrong password are indistinguishable, in both the returned error
// and the time taken.
func (s *UserService) VerifyCredentials(ctx context.Context, email, password string) (domain.User, error) {
	normalized, err := domain.NormalizeEmail(email)
	if err != nil {
		return domain.User{}, domain.ErrInvalidCredentials
	}

	user, err := s.repo.FindByEmail(ctx, normalized)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			if decoy := s.decoyHash(); decoy != "" {
				_ = s.hasher.Compare(decoy, password)
			}
			return domain.User{}, domain.ErrInvalidCredentials
		}
		return domain.User{}, err
	}

	if err := s.hasher.Compare(user.PasswordHash, password); err != nil {
		if errors.Is(err, domain.ErrInvalidCredentials) {
			return domain.User{}, domain.ErrInvalidCredentials
		}
		// A corrupt stored hash is an operational fault, not a failed sign-in.
		return domain.User{}, fmt.Errorf("compare password: %w", err)
	}

	return user, nil
}
