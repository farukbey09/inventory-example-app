package backend

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/hashicorp/vault/sdk/framework"
	"github.com/hashicorp/vault/sdk/logical"
)

const keysStoragePrefix = "key/"

// keyBytes is the entropy behind a generated key. 32 bytes is the same budget as
// a 256-bit secret; base64 makes it 43 printable characters.
const keyBytes = 32

// issuedKey is what the engine keeps about a key it handed out. The key material
// itself is stored so the engine can answer "is this key still valid" — an engine
// that only issued keys and forgot them could never revoke one.
type issuedKey struct {
	ID        string    `json:"id"`
	Role      string    `json:"role"`
	Scopes    []string  `json:"scopes"`
	Key       string    `json:"key"`
	IssuedAt  time.Time `json:"issued_at"`
	RequestID string    `json:"request_id"`
}

func pathCredentials(b *backend) *framework.Path {
	return &framework.Path{
		Pattern: "creds/" + framework.GenericNameRegex("role"),

		Fields: map[string]*framework.FieldSchema{
			"role": {
				Type:        framework.TypeLowerCaseString,
				Description: "Name of the role to issue a key for.",
				Required:    true,
			},
		},

		Operations: map[logical.Operation]framework.OperationHandler{
			// A read that generates. This is the shape every dynamic secrets
			// engine has: the caller reads, and the engine creates something new
			// with a lease attached.
			logical.ReadOperation: &framework.PathOperation{
				Callback: b.pathCredentialsRead,
				Summary:  "Generate a new API key for the given role.",
			},
		},

		HelpSynopsis:    "Issue a short-lived API key.",
		HelpDescription: "Each read returns a new key with its own lease. Revoking the lease deletes the key.",
	}
}

func (b *backend) pathCredentialsRead(ctx context.Context, req *logical.Request, data *framework.FieldData) (*logical.Response, error) {
	roleName := data.Get("role").(string)

	role, err := b.readRole(ctx, req.Storage, roleName)
	if err != nil {
		return nil, err
	}
	if role == nil {
		return logical.ErrorResponse("role %q does not exist", roleName), nil
	}

	cfg, err := b.readConfig(ctx, req.Storage)
	if err != nil {
		return nil, err
	}

	id, err := generateID()
	if err != nil {
		return nil, err
	}
	material, err := generateKey()
	if err != nil {
		return nil, err
	}

	key := issuedKey{
		ID:       id,
		Role:     role.Name,
		Scopes:   role.Scopes,
		Key:      fmt.Sprintf("%s_%s_%s", cfg.KeyPrefix, role.Name, material),
		IssuedAt: time.Now().UTC(),
		// Recording the request id ties a key back to the audit log entry that
		// created it.
		RequestID: req.ID,
	}

	entry, err := logical.StorageEntryJSON(keysStoragePrefix+key.ID, key)
	if err != nil {
		return nil, fmt.Errorf("encode issued key: %w", err)
	}
	if err := req.Storage.Put(ctx, entry); err != nil {
		return nil, fmt.Errorf("store issued key: %w", err)
	}

	// b.Secret(...).Response is what attaches the lease. The first map is returned
	// to the caller; the second is internal — Vault keeps it with the lease and
	// hands it back on renew and revoke, and the caller never sees it.
	resp := b.Secret(secretTypeAPIKey).Response(
		map[string]any{
			"api_key": key.Key,
			"key_id":  key.ID,
			"role":    key.Role,
			"scopes":  key.Scopes,
		},
		map[string]any{
			"key_id": key.ID,
			"role":   key.Role,
		},
	)

	resp.Secret.TTL = role.TTL
	resp.Secret.MaxTTL = role.MaxTTL

	b.Logger().Info("issued api key",
		"role", role.Name,
		"key_id", key.ID,
		"ttl", role.TTL.String(),
		// The key itself is never logged.
	)

	return resp, nil
}

// secretAPIKey declares the lease type, with the callbacks Vault invokes when a
// lease is renewed or revoked. Without a Revoke handler an expired lease would
// disappear from Vault while the credential kept working.
func secretAPIKey(b *backend) *framework.Secret {
	return &framework.Secret{
		Type: secretTypeAPIKey,

		Fields: map[string]*framework.FieldSchema{
			"api_key": {
				Type:        framework.TypeString,
				Description: "The generated API key.",
			},
			"key_id": {
				Type:        framework.TypeString,
				Description: "Identifier of the key, used for revocation.",
			},
		},

		Renew:  b.secretRenew,
		Revoke: b.secretRevoke,
	}
}

func (b *backend) secretRenew(ctx context.Context, req *logical.Request, _ *framework.FieldData) (*logical.Response, error) {
	roleName, err := internalString(req, "role")
	if err != nil {
		return nil, err
	}

	// Re-read the role on every renewal: if it was deleted or its TTL shortened
	// since the key was issued, the renewal must reflect that rather than extend
	// on stale terms.
	role, err := b.readRole(ctx, req.Storage, roleName)
	if err != nil {
		return nil, err
	}
	if role == nil {
		return nil, fmt.Errorf("role %q no longer exists", roleName)
	}

	resp := &logical.Response{Secret: req.Secret}
	resp.Secret.TTL = role.TTL
	resp.Secret.MaxTTL = role.MaxTTL
	return resp, nil
}

func (b *backend) secretRevoke(ctx context.Context, req *logical.Request, _ *framework.FieldData) (*logical.Response, error) {
	keyID, err := internalString(req, "key_id")
	if err != nil {
		return nil, err
	}

	if err := req.Storage.Delete(ctx, keysStoragePrefix+keyID); err != nil {
		return nil, fmt.Errorf("delete issued key %q: %w", keyID, err)
	}

	b.Logger().Info("revoked api key", "key_id", keyID)
	return nil, nil
}

// internalString pulls a value out of the lease's internal data, which is the
// only state a revoke callback gets — the original request is long gone.
func internalString(req *logical.Request, field string) (string, error) {
	if req.Secret == nil {
		return "", fmt.Errorf("request carries no lease")
	}
	raw, ok := req.Secret.InternalData[field]
	if !ok {
		return "", fmt.Errorf("lease is missing internal field %q", field)
	}
	value, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("lease field %q is not a string", field)
	}
	return value, nil
}

func generateKey() (string, error) {
	buf := make([]byte, keyBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate key material: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func generateID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate key id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
