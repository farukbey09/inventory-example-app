# vault-plugin-secrets-apikey

A Vault secrets engine that issues short-lived API keys against named roles.
Small enough to read in one sitting.

```bash
make test      # backend tests, no Vault server involved
make deploy    # bake into a Vault image, reload the pod, reconfigure
make demo      # issue a key, list leases
```

## What it does

```
config                 engine settings: key prefix, ceiling on role TTLs
roles/<name>           what a credential looks like: scopes, ttl, max_ttl
roles/?                LIST
creds/<name>           READ here to mint a key — leased, revocable
```

```bash
vault write apikey/config key_prefix=inv max_ttl=12h

vault write apikey/roles/inventory-reader \
  scopes="products:read,products:list" ttl=5m max_ttl=1h

vault read apikey/creds/inventory-reader
# lease_id         apikey/creds/inventory-reader/1piRzj...
# lease_duration   5m
# api_key          inv_inventory-reader_DCjEh17up9j3WjHGCJ...
```

Every read returns a different key. When the lease expires or is revoked, Vault
calls back into the plugin and the key is deleted from storage.

## How it is put together

```
main.go                 plugin.ServeMultiplex — the process Vault launches
backend/backend.go      Factory and the framework.Backend definition
backend/path_config.go  config
backend/path_roles.go   roles/<name> CRUD and LIST
backend/path_creds.go   creds/<name>, the lease type, renew and revoke
```

`Factory` is the entry point Vault calls; its signature is fixed by
`logical.Factory`, which is why `main.go` needs to know nothing about the backend.
`b.Setup(ctx, conf)` wires the storage, logger and system view that Vault supplies
— skip it and the backend panics on the first request.

## Things worth knowing

**The plugin is a separate process.** Vault launches the binary and talks to it
over gRPC. Inside the running pod:

```
   12 vault  vault server -dev -dev-plugin-dir=/vault/plugins
  289 vault  /vault/plugins/vault-plugin-secrets-apikey
```

That isolation is the point: a plugin that panics takes down only itself, and
Vault verifies the binary's SHA256 before launching it.

**A read that creates.** `creds/<name>` is a `ReadOperation`, but it generates a
key and attaches a lease. That is the shape of every dynamic secrets engine, and
it is what separates one from a key/value store.

**`Response(data, internal)` — two maps, two audiences.** The first goes to the
caller. The second is kept by Vault with the lease and handed back on renew and
revoke; the caller never sees it. Revocation has nothing else to work from — the
original request is long gone — so anything revoke needs (here, the key id) has to
be in there.

**Without a `Revoke` handler the lease would expire in Vault while the credential
kept working.** Expiry is bookkeeping until something acts on it.

**`ExistenceCheck` decides Create vs Update.** Leave it out and a write fails with
"unsupported operation", which is a confusing way to learn this.

**`logical.ErrorResponse` is a 400; returning a Go `error` is a 500.** Bad input
from a caller should be the first; a broken backend the second.

**`PathAppend` and pattern order.** `roles/?$` is registered before
`roles/<name>`, or a LIST of `roles/` gets captured by the name pattern.

**`Invalidate` matters in a cluster.** Standby nodes learn about writes on the
active node through it, so any cached state has to be dropped there.

## A bug the tests caught

The first version validated `max_ttl >= ttl` *before* applying the engine's
ceiling. A role asking for `ttl=24h` under a `max_ttl=1h` engine was rejected with
"max_ttl cannot be shorter than ttl" — complaining about a value the caller never
set, instead of quietly capping it. The order is now: default, cap, then compare.

`TestConfig_CapsRoleTTL` pins that behaviour.

## Testing without Vault

The SDK ships `logical.TestBackendConfig()` and `logical.InmemStorage`, so the
whole engine runs in a unit test — no server, no socket, no plugin handshake:

```go
config := logical.TestBackendConfig()
config.StorageView = &logical.InmemStorage{}
b, _ := backend.Factory(context.Background(), config)

resp, _ := b.HandleRequest(ctx, &logical.Request{
    Operation: logical.ReadOperation,
    Path:      "creds/inventory-reader",
    Storage:   config.StorageView,
})
```

Revocation is tested by sending `logical.RevokeOperation` with the lease from the
issue call — exactly what Vault does when a lease expires.

## Deploying it

The binary is baked into a Vault image rather than copied into a running pod,
because a container filesystem does not survive a restart:

```dockerfile
FROM golang:1.26-alpine AS build
...
FROM hashicorp/vault:2.0.4
COPY --from=build --chmod=0555 /out/vault-plugin-secrets-apikey /vault/plugins/
```

In dev mode `-dev-plugin-dir=/vault/plugins` registers whatever it finds there. In
production the two steps are explicit, and the hash is the point:

```bash
vault plugin register -sha256=$(sha256sum ...) secret vault-plugin-secrets-apikey
vault secrets enable -path=apikey vault-plugin-secrets-apikey
```

Note the Vault Helm chart uses `updateStrategy: OnDelete`, so the pod must be
deleted by hand to pick up a new image — restarting a Vault node is not something
a chart should do on its own.
