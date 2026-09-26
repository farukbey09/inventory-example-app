// Package vault reads secrets from HashiCorp Vault using Kubernetes auth.
//
// The point of this adapter is that no credential ships with the service. The pod
// proves who it is with the ServiceAccount token the kubelet already mounts;
// Vault checks that token against the Kubernetes API (TokenReview), matches the
// ServiceAccount against a role, and returns a short-lived token carrying only the
// policies that role allows.
package vault

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/vault/api"
	auth "github.com/hashicorp/vault/api/auth/kubernetes"
)

// DefaultTokenPath is where the kubelet projects the ServiceAccount token.
const DefaultTokenPath = "/var/run/secrets/kubernetes.io/serviceaccount/token" //nolint:gosec // path, not a credential

type Config struct {
	// Address of the Vault server, e.g. http://vault.vault.svc:8200.
	Address string

	// Role is the Vault Kubernetes auth role this service logs in as. The role
	// binds a ServiceAccount name and namespace to a set of policies.
	Role string

	// TokenPath overrides where the ServiceAccount token is read from.
	TokenPath string

	// KVMount is the mount path of the KV v2 engine, e.g. "secret".
	KVMount string

	Timeout time.Duration
}

type Client struct {
	api     *api.Client
	kvMount string
}

// Login authenticates with Vault and returns a client carrying the issued token.
func Login(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.Address == "" {
		return nil, fmt.Errorf("vault address is required")
	}
	if cfg.Role == "" {
		return nil, fmt.Errorf("vault role is required")
	}
	if cfg.KVMount == "" {
		cfg.KVMount = "secret"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}

	apiCfg := api.DefaultConfig()
	apiCfg.Address = cfg.Address
	apiCfg.Timeout = cfg.Timeout

	client, err := api.NewClient(apiCfg)
	if err != nil {
		return nil, fmt.Errorf("create vault client: %w", err)
	}

	var opts []auth.LoginOption
	if cfg.TokenPath != "" && cfg.TokenPath != DefaultTokenPath {
		opts = append(opts, auth.WithServiceAccountTokenPath(cfg.TokenPath))
	}

	method, err := auth.NewKubernetesAuth(cfg.Role, opts...)
	if err != nil {
		return nil, fmt.Errorf("build kubernetes auth method: %w", err)
	}

	// Login both authenticates and stores the resulting token on the client, so
	// subsequent reads carry it automatically.
	secret, err := client.Auth().Login(ctx, method)
	if err != nil {
		return nil, fmt.Errorf("vault kubernetes login (role %q): %w", cfg.Role, err)
	}
	if secret == nil || secret.Auth == nil {
		return nil, fmt.Errorf("vault kubernetes login returned no token")
	}

	return &Client{api: client, kvMount: cfg.KVMount}, nil
}

// ReadKey returns one field of a KV v2 secret.
//
// path is the logical path without the mount and without the "data/" segment KV
// v2 inserts — KVv2().Get handles that, which is the thing that trips people up
// when they write the path by hand and get a 404.
func (c *Client) ReadKey(ctx context.Context, path, key string) (string, error) {
	secret, err := c.api.KVv2(c.kvMount).Get(ctx, path)
	if err != nil {
		return "", fmt.Errorf("read %s/%s: %w", c.kvMount, path, err)
	}
	if secret == nil || secret.Data == nil {
		return "", fmt.Errorf("secret %s/%s is empty", c.kvMount, path)
	}

	raw, ok := secret.Data[key]
	if !ok {
		return "", fmt.Errorf("secret %s/%s has no key %q", c.kvMount, path, key)
	}
	value, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("secret %s/%s key %q is not a string", c.kvMount, path, key)
	}
	if value == "" {
		return "", fmt.Errorf("secret %s/%s key %q is empty", c.kvMount, path, key)
	}

	return value, nil
}
