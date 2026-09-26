package backend_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/vault/sdk/logical"

	"github.com/farukbey09/inventory-example-app/plugins/vault-plugin-secrets-apikey/backend"
)

// The SDK ships an in-memory storage view and a static system view, so the whole
// engine can be exercised without a Vault server, a socket or a plugin handshake.
func newTestBackend(t *testing.T) (logical.Backend, logical.Storage) {
	t.Helper()

	config := logical.TestBackendConfig()
	config.StorageView = &logical.InmemStorage{}

	b, err := backend.Factory(context.Background(), config)
	if err != nil {
		t.Fatalf("Factory() error = %v", err)
	}
	return b, config.StorageView
}

func request(t *testing.T, b logical.Backend, storage logical.Storage, op logical.Operation, path string, data map[string]any) *logical.Response {
	t.Helper()

	resp, err := b.HandleRequest(context.Background(), &logical.Request{
		Operation: op,
		Path:      path,
		Storage:   storage,
		Data:      data,
	})
	if err != nil {
		t.Fatalf("%s %s: error = %v", op, path, err)
	}
	if resp != nil && resp.IsError() {
		t.Fatalf("%s %s: response error = %v", op, path, resp.Error())
	}
	return resp
}

func createRole(t *testing.T, b logical.Backend, storage logical.Storage, name string, data map[string]any) {
	t.Helper()
	request(t, b, storage, logical.CreateOperation, "roles/"+name, data)
}

func TestRole_CreateAndRead(t *testing.T) {
	b, storage := newTestBackend(t)

	createRole(t, b, storage, "reader", map[string]any{
		"scopes": "products:read,products:list",
		"ttl":    "10m",
	})

	resp := request(t, b, storage, logical.ReadOperation, "roles/reader", nil)
	if resp == nil {
		t.Fatal("read roles/reader returned nothing")
	}

	if got := resp.Data["ttl"].(int64); got != 600 {
		t.Errorf("ttl = %d, want 600", got)
	}
	scopes, ok := resp.Data["scopes"].([]string)
	if !ok || len(scopes) != 2 || scopes[0] != "products:read" {
		t.Errorf("scopes = %v, want [products:read products:list]", resp.Data["scopes"])
	}
}

func TestRole_RequiresScopes(t *testing.T) {
	b, storage := newTestBackend(t)

	resp, err := b.HandleRequest(context.Background(), &logical.Request{
		Operation: logical.CreateOperation,
		Path:      "roles/empty",
		Storage:   storage,
		Data:      map[string]any{"ttl": "5m"},
	})
	if err != nil {
		t.Fatalf("HandleRequest() error = %v", err)
	}
	// A rejected request is an error *response*, not a Go error: the caller gets
	// a 400, not a 500.
	if resp == nil || !resp.IsError() {
		t.Fatalf("response = %v, want an error response about missing scopes", resp)
	}
}

func TestRole_ListAndDelete(t *testing.T) {
	b, storage := newTestBackend(t)

	createRole(t, b, storage, "alpha", map[string]any{"scopes": "a:read"})
	createRole(t, b, storage, "beta", map[string]any{"scopes": "b:read"})

	resp := request(t, b, storage, logical.ListOperation, "roles/", nil)
	keys, _ := resp.Data["keys"].([]string)
	if len(keys) != 2 {
		t.Fatalf("keys = %v, want two roles", keys)
	}

	request(t, b, storage, logical.DeleteOperation, "roles/alpha", nil)

	resp = request(t, b, storage, logical.ReadOperation, "roles/alpha", nil)
	// A nil response is how this engine says "not found".
	if resp != nil {
		t.Errorf("read of a deleted role returned %v, want nil", resp)
	}
}

func TestCreds_IssuesKeyWithLease(t *testing.T) {
	b, storage := newTestBackend(t)

	createRole(t, b, storage, "reader", map[string]any{
		"scopes": "products:read",
		"ttl":    "10m",
	})

	resp := request(t, b, storage, logical.ReadOperation, "creds/reader", nil)
	if resp == nil {
		t.Fatal("creds/reader returned nothing")
	}

	if resp.Secret == nil {
		t.Fatal("response carries no lease: a dynamic secret must be leased or it can never be revoked")
	}
	if resp.Secret.TTL != 10*time.Minute {
		t.Errorf("lease TTL = %s, want 10m", resp.Secret.TTL)
	}

	key, _ := resp.Data["api_key"].(string)
	if !strings.HasPrefix(key, "inv_reader_") {
		t.Errorf("api_key = %q, want the configured prefix and role name", key)
	}
	if len(key) < 40 {
		t.Errorf("api_key is only %d characters, want the full random material", len(key))
	}

	// The caller must not be able to see the internal bookkeeping.
	if _, leaked := resp.Data["key_id_internal"]; leaked {
		t.Error("internal data leaked into the response")
	}
	if resp.Secret.InternalData["key_id"] == nil {
		t.Error("lease is missing key_id: revoke would have nothing to delete")
	}
}

func TestCreds_EveryReadIssuesADifferentKey(t *testing.T) {
	b, storage := newTestBackend(t)
	createRole(t, b, storage, "reader", map[string]any{"scopes": "products:read"})

	first := request(t, b, storage, logical.ReadOperation, "creds/reader", nil)
	second := request(t, b, storage, logical.ReadOperation, "creds/reader", nil)

	if first.Data["api_key"] == second.Data["api_key"] {
		t.Error("two reads produced the same key: this is a dynamic engine, not a key/value store")
	}
}

func TestCreds_UnknownRoleIsAnErrorResponse(t *testing.T) {
	b, storage := newTestBackend(t)

	resp, err := b.HandleRequest(context.Background(), &logical.Request{
		Operation: logical.ReadOperation,
		Path:      "creds/nope",
		Storage:   storage,
	})
	if err != nil {
		t.Fatalf("HandleRequest() error = %v", err)
	}
	if resp == nil || !resp.IsError() {
		t.Fatalf("response = %v, want an error response", resp)
	}
}

func TestRevoke_DeletesTheIssuedKey(t *testing.T) {
	b, storage := newTestBackend(t)
	createRole(t, b, storage, "reader", map[string]any{"scopes": "products:read"})

	issued := request(t, b, storage, logical.ReadOperation, "creds/reader", nil)
	keyID := issued.Secret.InternalData["key_id"].(string)

	stored, err := storage.Get(context.Background(), "key/"+keyID)
	if err != nil {
		t.Fatalf("storage.Get() error = %v", err)
	}
	if stored == nil {
		t.Fatal("issued key was not stored")
	}

	// This is what Vault calls when the lease expires or is revoked.
	_, err = b.HandleRequest(context.Background(), &logical.Request{
		Operation: logical.RevokeOperation,
		Path:      "creds/reader",
		Storage:   storage,
		Secret:    issued.Secret,
	})
	if err != nil {
		t.Fatalf("revoke error = %v", err)
	}

	stored, err = storage.Get(context.Background(), "key/"+keyID)
	if err != nil {
		t.Fatalf("storage.Get() error = %v", err)
	}
	if stored != nil {
		t.Error("key still exists after revocation: the credential would keep working past its lease")
	}
}

func TestRenew_FailsAfterTheRoleIsDeleted(t *testing.T) {
	b, storage := newTestBackend(t)
	createRole(t, b, storage, "reader", map[string]any{"scopes": "products:read", "ttl": "5m"})

	issued := request(t, b, storage, logical.ReadOperation, "creds/reader", nil)
	request(t, b, storage, logical.DeleteOperation, "roles/reader", nil)

	_, err := b.HandleRequest(context.Background(), &logical.Request{
		Operation: logical.RenewOperation,
		Path:      "creds/reader",
		Storage:   storage,
		Secret:    issued.Secret,
	})
	if err == nil {
		t.Fatal("renew succeeded after the role was deleted, want a failure")
	}
}

func TestConfig_CapsRoleTTL(t *testing.T) {
	b, storage := newTestBackend(t)

	request(t, b, storage, logical.CreateOperation, "config", map[string]any{
		"key_prefix": "acme",
		"max_ttl":    "1h",
	})

	// The role asks for more than the engine allows.
	resp, err := b.HandleRequest(context.Background(), &logical.Request{
		Operation: logical.CreateOperation,
		Path:      "roles/greedy",
		Storage:   storage,
		Data:      map[string]any{"scopes": "a:read", "ttl": "24h"},
	})
	if err != nil {
		t.Fatalf("HandleRequest() error = %v", err)
	}
	if resp == nil || len(resp.Warnings) == 0 {
		t.Error("expected a warning that the ttl was capped")
	}

	read := request(t, b, storage, logical.ReadOperation, "roles/greedy", nil)
	if got := read.Data["ttl"].(int64); got != 3600 {
		t.Errorf("ttl = %d, want it capped to 3600", got)
	}

	// The configured prefix must show up in the issued key.
	issued := request(t, b, storage, logical.ReadOperation, "creds/greedy", nil)
	if key := issued.Data["api_key"].(string); !strings.HasPrefix(key, "acme_greedy_") {
		t.Errorf("api_key = %q, want the configured prefix", key)
	}
}
