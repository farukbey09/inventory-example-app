package jwt_test

import (
	"errors"
	"testing"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/adapter/outbound/jwt"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/domain"
)

const testSecret = "a-test-secret-that-is-long-enough-32"

func newIssuer(t *testing.T, now func() time.Time) *jwt.Issuer {
	t.Helper()

	issuer, err := jwt.NewIssuer(jwt.Options{
		Secret:   testSecret,
		TTL:      15 * time.Minute,
		Issuer:   "auth-service",
		Audience: "inventory",
		Now:      now,
	})
	if err != nil {
		t.Fatalf("NewIssuer() error = %v", err)
	}
	return issuer
}

func testIdentity() domain.Identity {
	return domain.Identity{ID: uuid.New(), Email: "faruk@example.com", Name: "Faruk"}
}

func TestIssueThenParse_RoundTrips(t *testing.T) {
	issuer := newIssuer(t, time.Now)
	want := testIdentity()

	token, err := issuer.Issue(want)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}

	got, err := issuer.Parse(token.Value)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	if got.ID != want.ID || got.Email != want.Email || got.Name != want.Name {
		t.Errorf("Parse() = %+v, want %+v", got, want)
	}
	if !token.ExpiresAt.After(time.Now()) {
		t.Error("ExpiresAt is not in the future")
	}
}

func TestNewIssuer_RejectsShortSecret(t *testing.T) {
	_, err := jwt.NewIssuer(jwt.Options{Secret: "too-short", TTL: time.Minute})
	if err == nil {
		t.Fatal("NewIssuer() error = nil, want a rejection of the short secret")
	}
}

func TestParse_RejectsExpiredToken(t *testing.T) {
	issued := time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)
	issuer := newIssuer(t, func() time.Time { return issued })

	token, err := issuer.Issue(testIdentity())
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}

	// Same secret, clock moved past the TTL.
	later := newIssuer(t, func() time.Time { return issued.Add(16 * time.Minute) })

	_, err = later.Parse(token.Value)
	if !errors.Is(err, domain.ErrExpiredToken) {
		t.Fatalf("Parse() error = %v, want ErrExpiredToken", err)
	}
}

func TestParse_RejectsTokenSignedWithAnotherSecret(t *testing.T) {
	issuer := newIssuer(t, time.Now)

	other, err := jwt.NewIssuer(jwt.Options{
		Secret:   "a-different-secret-also-32-bytes-ok",
		TTL:      15 * time.Minute,
		Issuer:   "auth-service",
		Audience: "inventory",
	})
	if err != nil {
		t.Fatalf("NewIssuer() error = %v", err)
	}

	token, err := other.Issue(testIdentity())
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}

	if _, err := issuer.Parse(token.Value); !errors.Is(err, domain.ErrInvalidToken) {
		t.Fatalf("Parse() error = %v, want ErrInvalidToken", err)
	}
}

// The alg=none attack: a token with no signature must be refused even though the
// claims themselves are well formed.
func TestParse_RejectsUnsignedToken(t *testing.T) {
	issuer := newIssuer(t, time.Now)

	unsigned := jwtlib.NewWithClaims(jwtlib.SigningMethodNone, jwtlib.RegisteredClaims{
		Subject:   uuid.NewString(),
		Issuer:    "auth-service",
		Audience:  jwtlib.ClaimStrings{"inventory"},
		ExpiresAt: jwtlib.NewNumericDate(time.Now().Add(time.Hour)),
	})
	raw, err := unsigned.SignedString(jwtlib.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("building unsigned token: %v", err)
	}

	if _, err := issuer.Parse(raw); !errors.Is(err, domain.ErrInvalidToken) {
		t.Fatalf("Parse() error = %v, want ErrInvalidToken", err)
	}
}

func TestParse_RejectsWrongIssuerOrAudience(t *testing.T) {
	issuer := newIssuer(t, time.Now)

	cases := map[string]jwt.Options{
		"wrong issuer":   {Secret: testSecret, TTL: time.Hour, Issuer: "somebody-else", Audience: "inventory"},
		"wrong audience": {Secret: testSecret, TTL: time.Hour, Issuer: "auth-service", Audience: "another-app"},
	}

	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			foreign, err := jwt.NewIssuer(opts)
			if err != nil {
				t.Fatalf("NewIssuer() error = %v", err)
			}
			token, err := foreign.Issue(testIdentity())
			if err != nil {
				t.Fatalf("Issue() error = %v", err)
			}

			if _, err := issuer.Parse(token.Value); !errors.Is(err, domain.ErrInvalidToken) {
				t.Fatalf("Parse() error = %v, want ErrInvalidToken", err)
			}
		})
	}
}

func TestParse_RejectsGarbage(t *testing.T) {
	issuer := newIssuer(t, time.Now)

	for _, raw := range []string{"", "not-a-token", "a.b.c", "Bearer x.y.z"} {
		if _, err := issuer.Parse(raw); !errors.Is(err, domain.ErrInvalidToken) {
			t.Errorf("Parse(%q) error = %v, want ErrInvalidToken", raw, err)
		}
	}
}

func TestBearerToken(t *testing.T) {
	cases := []struct {
		header  string
		want    string
		wantErr error
	}{
		{"Bearer abc.def.ghi", "abc.def.ghi", nil},
		{"bearer abc.def.ghi", "abc.def.ghi", nil},
		{"", "", domain.ErrMissingToken},
		{"abc.def.ghi", "", domain.ErrMalformedToken},
		{"Basic dXNlcjpwYXNz", "", domain.ErrMalformedToken},
		{"Bearer ", "", domain.ErrMalformedToken},
	}

	for _, tc := range cases {
		got, err := domain.BearerToken(tc.header)
		if !errors.Is(err, tc.wantErr) {
			t.Errorf("BearerToken(%q) error = %v, want %v", tc.header, err, tc.wantErr)
			continue
		}
		if got != tc.want {
			t.Errorf("BearerToken(%q) = %q, want %q", tc.header, got, tc.want)
		}
	}
}
