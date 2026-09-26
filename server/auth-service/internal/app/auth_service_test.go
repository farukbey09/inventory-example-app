package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/app"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/domain"
)

type fakeDirectory struct {
	identity domain.Identity
	err      error

	createCalls int
	verifyCalls int
	lastCreds   domain.Credentials
}

func (d *fakeDirectory) Create(_ context.Context, _ port.Register) (domain.Identity, error) {
	d.createCalls++
	return d.identity, d.err
}

func (d *fakeDirectory) Verify(_ context.Context, creds domain.Credentials) (domain.Identity, error) {
	d.verifyCalls++
	d.lastCreds = creds
	return d.identity, d.err
}

func (d *fakeDirectory) Health(context.Context) error { return d.err }

type fakeIssuer struct {
	issued   domain.Identity
	token    domain.Token
	issueErr error
	parseErr error
}

func (i *fakeIssuer) Issue(identity domain.Identity) (domain.Token, error) {
	i.issued = identity
	if i.issueErr != nil {
		return domain.Token{}, i.issueErr
	}
	return i.token, nil
}

func (i *fakeIssuer) Parse(string) (domain.Identity, error) {
	if i.parseErr != nil {
		return domain.Identity{}, i.parseErr
	}
	return i.issued, nil
}

func newSUT(identity domain.Identity, dirErr error) (*app.AuthService, *fakeDirectory, *fakeIssuer) {
	dir := &fakeDirectory{identity: identity, err: dirErr}
	issuer := &fakeIssuer{token: domain.Token{
		Value:     "signed.jwt.value",
		ExpiresAt: time.Date(2026, 9, 25, 12, 15, 0, 0, time.UTC),
	}}
	return app.NewAuthService(dir, issuer), dir, issuer
}

func testIdentity() domain.Identity {
	return domain.Identity{ID: uuid.New(), Email: "faruk@example.com", Name: "Faruk"}
}

func TestLogin_IssuesTokenForVerifiedUser(t *testing.T) {
	want := testIdentity()
	svc, dir, issuer := newSUT(want, nil)

	session, err := svc.Login(context.Background(), domain.Credentials{
		Email: "faruk@example.com", Password: "correct-horse-1",
	})
	if err != nil {
		t.Fatalf("Login() error = %v, want nil", err)
	}

	if session.Token.Value == "" {
		t.Error("Token.Value is empty, want a signed token")
	}
	if session.Identity.ID != want.ID {
		t.Errorf("Identity.ID = %v, want %v", session.Identity.ID, want.ID)
	}
	if issuer.issued.ID != want.ID {
		t.Errorf("issuer signed %v, want the verified identity %v", issuer.issued.ID, want.ID)
	}
	if dir.verifyCalls != 1 {
		t.Errorf("Verify called %d times, want 1", dir.verifyCalls)
	}
}

func TestLogin_PassesRejectionThroughUnchanged(t *testing.T) {
	svc, _, _ := newSUT(domain.Identity{}, domain.ErrInvalidCredentials)

	_, err := svc.Login(context.Background(), domain.Credentials{
		Email: "faruk@example.com", Password: "wrong-password-1",
	})
	if !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("Login() error = %v, want ErrInvalidCredentials", err)
	}
}

// An unreachable user-service must not be reported as a rejected password: the
// credentials were never checked.
func TestLogin_DistinguishesOutageFromRejection(t *testing.T) {
	svc, _, _ := newSUT(domain.Identity{}, domain.ErrDirectoryUnavailable)

	_, err := svc.Login(context.Background(), domain.Credentials{
		Email: "faruk@example.com", Password: "correct-horse-1",
	})
	if !errors.Is(err, domain.ErrDirectoryUnavailable) {
		t.Fatalf("Login() error = %v, want ErrDirectoryUnavailable", err)
	}
	if errors.Is(err, domain.ErrInvalidCredentials) {
		t.Error("an outage was reported as invalid credentials")
	}
}

func TestLogin_RejectsEmptyInputWithoutCallingUserService(t *testing.T) {
	cases := map[string]domain.Credentials{
		"no email":    {Email: "", Password: "correct-horse-1"},
		"no password": {Email: "faruk@example.com", Password: ""},
	}

	for name, creds := range cases {
		t.Run(name, func(t *testing.T) {
			svc, dir, _ := newSUT(testIdentity(), nil)

			if _, err := svc.Login(context.Background(), creds); err == nil {
				t.Fatal("Login() error = nil, want a validation error")
			}
			if dir.verifyCalls != 0 {
				t.Errorf("Verify called %d times, want 0", dir.verifyCalls)
			}
		})
	}
}

func TestRegister_CreatesUserThenSignsIn(t *testing.T) {
	want := testIdentity()
	svc, dir, _ := newSUT(want, nil)

	session, err := svc.Register(context.Background(), port.Register{
		Email: "faruk@example.com", Name: "Faruk", Password: "correct-horse-1",
	})
	if err != nil {
		t.Fatalf("Register() error = %v, want nil", err)
	}
	if dir.createCalls != 1 {
		t.Errorf("Create called %d times, want 1", dir.createCalls)
	}
	if session.Token.Value == "" {
		t.Error("Token.Value is empty: register should return a usable session")
	}
}

func TestRegister_PassesEmailTakenThrough(t *testing.T) {
	svc, _, _ := newSUT(domain.Identity{}, domain.ErrEmailTaken)

	_, err := svc.Register(context.Background(), port.Register{
		Email: "faruk@example.com", Name: "Faruk", Password: "correct-horse-1",
	})
	if !errors.Is(err, domain.ErrEmailTaken) {
		t.Fatalf("Register() error = %v, want ErrEmailTaken", err)
	}
}

func TestRegister_RejectsShortPasswordWithoutCallingUserService(t *testing.T) {
	svc, dir, _ := newSUT(testIdentity(), nil)

	_, err := svc.Register(context.Background(), port.Register{
		Email: "faruk@example.com", Name: "Faruk", Password: "short1",
	})
	if _, ok := domain.AsValidationError(err); !ok {
		t.Fatalf("Register() error = %v, want a validation error", err)
	}
	if dir.createCalls != 0 {
		t.Errorf("Create called %d times, want 0", dir.createCalls)
	}
}

func TestAuthenticate_DoesNotCallUserService(t *testing.T) {
	want := testIdentity()
	svc, dir, issuer := newSUT(want, nil)
	issuer.issued = want

	got, err := svc.Authenticate(context.Background(), "signed.jwt.value")
	if err != nil {
		t.Fatalf("Authenticate() error = %v, want nil", err)
	}
	if got.ID != want.ID {
		t.Errorf("ID = %v, want %v", got.ID, want.ID)
	}
	if dir.verifyCalls != 0 || dir.createCalls != 0 {
		t.Error("Authenticate called user-service: validating a token must not cost a round trip")
	}
}

func TestAuthenticate_PassesTokenErrorsThrough(t *testing.T) {
	for _, want := range []error{domain.ErrInvalidToken, domain.ErrExpiredToken} {
		svc, _, issuer := newSUT(testIdentity(), nil)
		issuer.parseErr = want

		_, err := svc.Authenticate(context.Background(), "whatever")
		if !errors.Is(err, want) {
			t.Errorf("Authenticate() error = %v, want %v", err, want)
		}
	}
}
