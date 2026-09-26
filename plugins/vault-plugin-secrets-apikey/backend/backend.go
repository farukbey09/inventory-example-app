// Package backend implements a Vault secrets engine that issues short-lived API
// keys.
//
// The shape is the one every secrets engine follows:
//
//	config        engine-wide settings, written once by an operator
//	roles/<name>  what a kind of credential looks like (TTL, scopes)
//	creds/<name>  read here to mint a new credential against that role
//
// Reading creds/<name> is a *read* that changes state — it generates a key and
// attaches a lease. When the lease expires or is revoked, Vault calls back into
// this plugin, and the key stops existing. That callback is the whole reason a
// dynamic secrets engine is more than a key/value store.
package backend

import (
	"context"
	"strings"

	"github.com/hashicorp/vault/sdk/framework"
	"github.com/hashicorp/vault/sdk/logical"
)

// secretTypeAPIKey names the lease type this engine issues. Vault uses it to
// route renew and revoke callbacks back to the right handler.
const secretTypeAPIKey = "apikey"

type backend struct {
	*framework.Backend
}

// Factory is what Vault calls to construct the backend. Its signature is fixed by
// logical.Factory, which is why main.go can hand it over without knowing anything
// about this package.
func Factory(ctx context.Context, conf *logical.BackendConfig) (logical.Backend, error) {
	b := newBackend()
	// Setup wires the storage, the logger and the system view supplied by Vault.
	// Forgetting it produces a backend that panics on the first request.
	if err := b.Setup(ctx, conf); err != nil {
		return nil, err
	}
	return b, nil
}

func newBackend() *backend {
	var b backend

	b.Backend = &framework.Backend{
		Help: strings.TrimSpace(backendHelp),

		// TypeLogical marks this as a secrets engine. TypeCredential would make it
		// an auth method instead — same framework, different mount table.
		BackendType: logical.TypeLogical,

		PathsSpecial: &logical.Paths{
			// Seal-wrapped paths get an extra layer of encryption at rest, on top
			// of the barrier. Worth it for engine credentials, which are the keys
			// to whatever this engine talks to.
			SealWrapStorage: []string{
				"config",
			},
		},

		Paths: framework.PathAppend(
			[]*framework.Path{
				pathConfig(&b),
				pathCredentials(&b),
			},
			pathRoles(&b),
		),

		Secrets: []*framework.Secret{
			secretAPIKey(&b),
		},

		// Invalidate is called on every node when a storage key changes. In a
		// cluster, standby nodes learn about a write on the active node this way;
		// a backend that caches anything must drop it here.
		Invalidate: b.invalidate,
	}

	return &b
}

func (b *backend) invalidate(_ context.Context, key string) {
	if key == configStoragePath {
		b.Logger().Debug("configuration invalidated, cached copy dropped")
	}
}

const backendHelp = `
The apikey secrets engine issues short-lived API keys against named roles.

Configure the engine at config/, define roles at roles/<name>, then read
creds/<name> to generate a key. Each key comes with a lease: when the lease
expires or is revoked, the key is deleted from storage and stops being valid.
`
