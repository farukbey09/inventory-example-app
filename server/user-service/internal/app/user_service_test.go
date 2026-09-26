package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/user-service/internal/app"
	"github.com/farukbey09/inventory-example-app/server/user-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/user-service/internal/domain"
)

type fakeRepo struct {
	users    map[uuid.UUID]domain.User
	failWith error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{users: make(map[uuid.UUID]domain.User)}
}

func (r *fakeRepo) Create(_ context.Context, u domain.User) error {
	if r.failWith != nil {
		return r.failWith
	}
	for _, existing := range r.users {
		if existing.Email == u.Email {
			return domain.ErrEmailTaken
		}
	}
	r.users[u.ID] = u
	return nil
}

func (r *fakeRepo) Update(_ context.Context, u domain.User) error {
	if r.failWith != nil {
		return r.failWith
	}
	if _, ok := r.users[u.ID]; !ok {
		return domain.ErrUserNotFound
	}
	for id, existing := range r.users {
		if id != u.ID && existing.Email == u.Email {
			return domain.ErrEmailTaken
		}
	}
	r.users[u.ID] = u
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, id uuid.UUID) error {
	if _, ok := r.users[id]; !ok {
		return domain.ErrUserNotFound
	}
	delete(r.users, id)
	return nil
}

func (r *fakeRepo) FindByID(_ context.Context, id uuid.UUID) (domain.User, error) {
	u, ok := r.users[id]
	if !ok {
		return domain.User{}, domain.ErrUserNotFound
	}
	return u, nil
}

func (r *fakeRepo) FindByEmail(_ context.Context, email string) (domain.User, error) {
	for _, u := range r.users {
		if u.Email == email {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrUserNotFound
}

func (r *fakeRepo) List(_ context.Context, q port.ListQuery) (port.Page, error) {
	all := make([]domain.User, 0, len(r.users))
	for _, u := range r.users {
		all = append(all, u)
	}

	total := len(all)
	if q.Offset >= total {
		return port.Page{Users: nil, Total: total}, nil
	}
	end := min(q.Offset+q.Limit, total)
	return port.Page{Users: all[q.Offset:end], Total: total}, nil
}

// fakeHasher is reversible on purpose: the tests are about the use cases, and a
// real KDF would only make them slow.
type fakeHasher struct{ calls int }

func (h *fakeHasher) Hash(plaintext string) (string, error) {
	h.calls++
	return "hashed:" + plaintext, nil
}

func (h *fakeHasher) Compare(hash, plaintext string) error {
	h.calls++
	if hash != "hashed:"+plaintext {
		return domain.ErrInvalidCredentials
	}
	return nil
}

func fixedClock(t time.Time) port.Clock {
	return func() time.Time { return t }
}

func newSUT(t *testing.T) (*app.UserService, *fakeRepo, *fakeHasher) {
	t.Helper()
	repo := newFakeRepo()
	hasher := &fakeHasher{}
	svc := app.NewUserService(repo, hasher, fixedClock(time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)))
	return svc, repo, hasher
}

const validPassword = "correct-horse-1"

func TestRegister_StoresNormalizedUserWithHashedPassword(t *testing.T) {
	svc, repo, _ := newSUT(t)

	user, err := svc.Register(context.Background(), port.CreateUser{
		Email:    "  Faruk@Example.COM ",
		Name:     "  Faruk  ",
		Password: validPassword,
	})
	if err != nil {
		t.Fatalf("Register() error = %v, want nil", err)
	}

	if user.Email != "faruk@example.com" {
		t.Errorf("Email = %q, want normalized %q", user.Email, "faruk@example.com")
	}
	if user.Name != "Faruk" {
		t.Errorf("Name = %q, want trimmed %q", user.Name, "Faruk")
	}
	if user.PasswordHash == validPassword || !strings.HasPrefix(user.PasswordHash, "hashed:") {
		t.Errorf("PasswordHash = %q, want the hashed form, never the plaintext", user.PasswordHash)
	}
	if user.ID == uuid.Nil {
		t.Error("ID is the zero uuid, want a generated identity")
	}

	stored, err := repo.FindByID(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("user was not persisted: %v", err)
	}
	if stored.ID != user.ID {
		t.Errorf("stored ID = %v, want %v", stored.ID, user.ID)
	}
}

func TestRegister_RejectsDuplicateEmailRegardlessOfCase(t *testing.T) {
	svc, _, _ := newSUT(t)
	ctx := context.Background()

	first := port.CreateUser{Email: "faruk@example.com", Name: "Faruk", Password: validPassword}
	if _, err := svc.Register(ctx, first); err != nil {
		t.Fatalf("first Register() error = %v, want nil", err)
	}

	second := port.CreateUser{Email: "FARUK@example.com ", Name: "Other", Password: validPassword}
	_, err := svc.Register(ctx, second)
	if !errors.Is(err, domain.ErrEmailTaken) {
		t.Fatalf("second Register() error = %v, want ErrEmailTaken", err)
	}
}

func TestRegister_RejectsWeakPasswordBeforeHashing(t *testing.T) {
	svc, repo, hasher := newSUT(t)

	_, err := svc.Register(context.Background(), port.CreateUser{
		Email:    "faruk@example.com",
		Name:     "Faruk",
		Password: "short1",
	})

	ve, ok := domain.AsValidationError(err)
	if !ok {
		t.Fatalf("Register() error = %v, want *domain.ValidationError", err)
	}
	if ve.Field != "password" {
		t.Errorf("ValidationError.Field = %q, want %q", ve.Field, "password")
	}
	if hasher.calls != 0 {
		t.Errorf("hasher called %d times, want 0: validation must run before the expensive hash", hasher.calls)
	}
	if len(repo.users) != 0 {
		t.Errorf("repo holds %d users, want 0", len(repo.users))
	}
}

func TestRegister_RejectsInvalidEmail(t *testing.T) {
	svc, _, _ := newSUT(t)

	for _, email := range []string{"", "   ", "not-an-email", "a@b@c.com", "faruk@"} {
		_, err := svc.Register(context.Background(), port.CreateUser{
			Email: email, Name: "Faruk", Password: validPassword,
		})
		if _, ok := domain.AsValidationError(err); !ok {
			t.Errorf("Register(email=%q) error = %v, want a validation error", email, err)
		}
	}
}

func TestVerifyCredentials_SucceedsWithCorrectPassword(t *testing.T) {
	svc, _, _ := newSUT(t)
	ctx := context.Background()

	created, err := svc.Register(ctx, port.CreateUser{
		Email: "faruk@example.com", Name: "Faruk", Password: validPassword,
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	got, err := svc.VerifyCredentials(ctx, "Faruk@Example.com", validPassword)
	if err != nil {
		t.Fatalf("VerifyCredentials() error = %v, want nil", err)
	}
	if got.ID != created.ID {
		t.Errorf("ID = %v, want %v", got.ID, created.ID)
	}
}

func TestVerifyCredentials_HidesWhetherTheAccountExists(t *testing.T) {
	svc, _, hasher := newSUT(t)
	ctx := context.Background()

	if _, err := svc.Register(ctx, port.CreateUser{
		Email: "faruk@example.com", Name: "Faruk", Password: validPassword,
	}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	cases := map[string]struct{ email, password string }{
		"wrong password":  {"faruk@example.com", "wrong-password-1"},
		"unknown email":   {"nobody@example.com", validPassword},
		"malformed email": {"not-an-email", validPassword},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			before := hasher.calls

			_, err := svc.VerifyCredentials(ctx, tc.email, tc.password)

			if !errors.Is(err, domain.ErrInvalidCredentials) {
				t.Fatalf("error = %v, want ErrInvalidCredentials", err)
			}
			if _, isValidation := domain.AsValidationError(err); isValidation {
				t.Error("error is a validation error, which would reveal that the address is not registered")
			}
			if name == "unknown email" && hasher.calls == before {
				t.Error("no hash comparison ran for an unknown e-mail: the timing difference leaks whether the account exists")
			}
		})
	}
}

func TestUpdate_NilFieldsAreLeftUnchanged(t *testing.T) {
	svc, _, _ := newSUT(t)
	ctx := context.Background()

	created, err := svc.Register(ctx, port.CreateUser{
		Email: "faruk@example.com", Name: "Faruk", Password: validPassword,
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	newName := "Faruk Onder"
	updated, err := svc.Update(ctx, port.UpdateUser{ID: created.ID, Name: &newName})
	if err != nil {
		t.Fatalf("Update() error = %v, want nil", err)
	}

	if updated.Name != newName {
		t.Errorf("Name = %q, want %q", updated.Name, newName)
	}
	if updated.Email != created.Email {
		t.Errorf("Email = %q, want it untouched (%q)", updated.Email, created.Email)
	}
	if updated.PasswordHash != created.PasswordHash {
		t.Error("PasswordHash changed, want it untouched when Password is nil")
	}
}

func TestUpdate_RejectsWeakNewPassword(t *testing.T) {
	svc, _, _ := newSUT(t)
	ctx := context.Background()

	created, err := svc.Register(ctx, port.CreateUser{
		Email: "faruk@example.com", Name: "Faruk", Password: validPassword,
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	weak := "nodigits"
	if _, err := svc.Update(ctx, port.UpdateUser{ID: created.ID, Password: &weak}); err == nil {
		t.Fatal("Update() error = nil, want a validation error")
	}

	stored, err := svc.VerifyCredentials(ctx, created.Email, validPassword)
	if err != nil {
		t.Fatalf("original password no longer works after a rejected update: %v", err)
	}
	if stored.ID != created.ID {
		t.Errorf("ID = %v, want %v", stored.ID, created.ID)
	}
}

func TestUpdate_ReportsMissingUser(t *testing.T) {
	svc, _, _ := newSUT(t)

	name := "Ghost"
	_, err := svc.Update(context.Background(), port.UpdateUser{ID: uuid.New(), Name: &name})
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("Update() error = %v, want ErrUserNotFound", err)
	}
}

func TestDelete_ReportsMissingUser(t *testing.T) {
	svc, _, _ := newSUT(t)

	err := svc.Delete(context.Background(), uuid.New())
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("Delete() error = %v, want ErrUserNotFound", err)
	}
}

func TestList_ClampsLimitToTheMaximum(t *testing.T) {
	svc, repo, _ := newSUT(t)
	ctx := context.Background()

	for i := range port.MaxPageSize + 10 {
		u := domain.User{
			ID:           uuid.New(),
			Email:        uuid.NewString() + "@example.com",
			Name:         "User",
			PasswordHash: "hashed:x",
		}
		if err := repo.Create(ctx, u); err != nil {
			t.Fatalf("seeding user %d: %v", i, err)
		}
	}

	page, err := svc.List(ctx, port.ListQuery{Limit: 10_000})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(page.Users) != port.MaxPageSize {
		t.Errorf("len(Users) = %d, want %d", len(page.Users), port.MaxPageSize)
	}
	if page.Total != port.MaxPageSize+10 {
		t.Errorf("Total = %d, want %d", page.Total, port.MaxPageSize+10)
	}
}

func TestList_AppliesDefaultLimitWhenUnset(t *testing.T) {
	svc, repo, _ := newSUT(t)
	ctx := context.Background()

	for range port.DefaultPageSize + 5 {
		if err := repo.Create(ctx, domain.User{
			ID:    uuid.New(),
			Email: uuid.NewString() + "@example.com",
			Name:  "User",
		}); err != nil {
			t.Fatalf("seeding: %v", err)
		}
	}

	page, err := svc.List(ctx, port.ListQuery{})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(page.Users) != port.DefaultPageSize {
		t.Errorf("len(Users) = %d, want the default %d", len(page.Users), port.DefaultPageSize)
	}
}
