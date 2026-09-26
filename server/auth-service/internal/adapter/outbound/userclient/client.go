// Package userclient implements port.UserDirectory against user-service's HTTP API.
package userclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/app/port"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/domain"
	"github.com/farukbey09/inventory-example-app/server/auth-service/internal/tracing"
)

// maxErrorBody bounds how much of a failed response we read before giving up, so
// a misrouted request returning a huge HTML page cannot exhaust memory.
const maxErrorBody = 8 << 10

type Client struct {
	baseURL    string
	http       *http.Client
	maxRetries int
	backoff    time.Duration
	log        *slog.Logger
}

type Options struct {
	BaseURL string
	Timeout time.Duration

	// MaxRetries applies to idempotent calls only. See do().
	MaxRetries int
	Backoff    time.Duration
	Logger     *slog.Logger
}

func New(opts Options) (*Client, error) {
	if opts.BaseURL == "" {
		return nil, errors.New("user-service base url is required")
	}
	if _, err := url.ParseRequestURI(opts.BaseURL); err != nil {
		return nil, fmt.Errorf("parse user-service base url: %w", err)
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Second
	}
	if opts.Backoff <= 0 {
		opts.Backoff = 100 * time.Millisecond
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}

	return &Client{
		baseURL:    strings.TrimRight(opts.BaseURL, "/"),
		http:       &http.Client{Timeout: opts.Timeout},
		maxRetries: opts.MaxRetries,
		backoff:    opts.Backoff,
		log:        opts.Logger,
	}, nil
}

var _ port.UserDirectory = (*Client)(nil)

type createRequest struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

type verifyRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userPayload struct {
	ID    uuid.UUID `json:"id"`
	Email string    `json:"email"`
	Name  string    `json:"name"`
}

type errorPayload struct {
	Error string `json:"error"`
	Field string `json:"field"`
}

// Create registers a user. It is deliberately *not* retried: POST /users is not
// idempotent, so a retry after a timeout — where the first request may well have
// succeeded — risks creating the account twice. Making it safe needs an
// idempotency key on user-service, which it does not have yet.
func (c *Client) Create(ctx context.Context, cmd port.Register) (domain.Identity, error) {
	body := createRequest{Email: cmd.Email, Name: cmd.Name, Password: cmd.Password}

	var user userPayload
	err := c.do(ctx, http.MethodPost, "/users", body, &user, false)
	if err != nil {
		return domain.Identity{}, err
	}
	return domain.Identity{ID: user.ID, Email: user.Email, Name: user.Name}, nil
}

// Verify checks credentials. Safe to retry: it changes no state.
func (c *Client) Verify(ctx context.Context, creds domain.Credentials) (domain.Identity, error) {
	body := verifyRequest{Email: creds.Email, Password: creds.Password}

	var user userPayload
	err := c.do(ctx, http.MethodPost, "/internal/users/verify", body, &user, true)
	if err != nil {
		return domain.Identity{}, err
	}
	return domain.Identity{ID: user.ID, Email: user.Email, Name: user.Name}, nil
}

// Health backs this service's readiness probe.
func (c *Client) Health(ctx context.Context) error {
	return c.do(ctx, http.MethodGet, "/healthz", nil, nil, true)
}

func (c *Client) do(ctx context.Context, method, path string, body, out any, retryable bool) error {
	attempts := 1
	if retryable {
		attempts += c.maxRetries
	}

	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		err := c.attempt(ctx, method, path, body, out)
		if err == nil {
			return nil
		}
		lastErr = err

		// Only transport failures and 5xx are worth another try. A 401 or a 422 is
		// a decision, not a hiccup, and retrying it just doubles the load.
		if !errors.Is(err, domain.ErrDirectoryUnavailable) || attempt == attempts {
			return err
		}

		// Exponential backoff with jitter: without the random component, every
		// replica that failed at the same moment retries at the same moment and
		// keeps the dependency down.
		delay := c.backoff * time.Duration(1<<(attempt-1))
		jitter := time.Duration(rand.Int64N(int64(delay / 2)))

		c.log.Warn("user-service call failed, retrying",
			slog.String("path", path),
			slog.Int("attempt", attempt),
			slog.Duration("delay", delay+jitter),
			slog.String("error", err.Error()),
		)

		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %w", domain.ErrDirectoryUnavailable, ctx.Err())
		case <-time.After(delay + jitter):
		}
	}
	return lastErr
}

func (c *Client) attempt(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// Pass the correlation id on, so one id ties both services' logs together.
	if id := tracing.RequestID(ctx); id != "" {
		req.Header.Set(tracing.RequestIDHeader, id)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", domain.ErrDirectoryUnavailable, err)
	}
	defer func() {
		// Drain before closing so the connection can be reused instead of being
		// torn down on every call.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBody))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if out == nil {
			return nil
		}
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("decode user-service response: %w", err)
		}
		return nil
	}

	return c.statusError(resp)
}

// statusError translates user-service's status codes into this service's domain
// errors, which is what keeps HTTP details out of the use cases.
func (c *Client) statusError(resp *http.Response) error {
	var payload errorPayload
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	_ = json.Unmarshal(raw, &payload)

	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return domain.ErrInvalidCredentials

	case http.StatusConflict:
		return domain.ErrEmailTaken

	case http.StatusUnprocessableEntity, http.StatusBadRequest:
		// user-service owns the password policy; surface its message and field so
		// the client sees the real reason instead of a generic 400.
		msg := payload.Error
		if msg == "" {
			msg = "request rejected by user-service"
		}
		return &domain.ValidationError{Field: payload.Field, Msg: msg}

	default:
		if resp.StatusCode >= 500 {
			return fmt.Errorf("%w: user-service returned %d", domain.ErrDirectoryUnavailable, resp.StatusCode)
		}
		return fmt.Errorf("user-service returned %d: %s", resp.StatusCode, payload.Error)
	}
}
