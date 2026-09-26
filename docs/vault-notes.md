# Vault — what I actually ran

Reference notes for the Vault integration, ordered by the point at which each
concept becomes necessary rather than the order a tutorial would use.

Setup: dev-mode Vault in the kind cluster (`helm install vault hashicorp/vault
--set server.dev.enabled=true`), reconfigured by
[`deploy/vault/bootstrap.sh`](../deploy/vault/bootstrap.sh).

## The mental model

Everything in Vault is a path, and every path is either a mount or inside one:

```
secret/      KV v2         static secrets
database/    database      dynamic PostgreSQL credentials
apikey/      custom plugin the engine in plugins/
auth/kubernetes/           how pods prove who they are
sys/                       control plane
```

Authorization is entirely path-based. There is no notion of "this user owns that
secret" — there are only policies granting capabilities on paths.

## Dev mode is not Vault

`vault status` in our cluster:

```
Sealed          false
Storage Type    inmem
Total Shares    1
Threshold       1
```

Three things are unlike production, and each hides a concept:

- **Unsealed automatically.** Real Vault starts *sealed*: the encryption key for
  the barrier is itself encrypted, and unsealing needs a threshold of Shamir key
  shares (or an auto-unseal KMS). Until then every request fails.
- **`inmem` storage.** Restarting the pod wipes everything — which is how the
  bootstrap script came to exist. Production uses Raft or Consul.
- **A root token exists at all.** Root is meant to be generated for an emergency
  and revoked afterwards.

## KV v2: the path trap

The CLI path and the API path are not the same:

```
vault kv get secret/inventory/jwt   →   GET secret/data/inventory/jwt
```

So the obvious policy does not work:

```hcl
path "secret/inventory/*" { capabilities = ["read"] }   # 403 on every read
```

```hcl
path "secret/data/inventory/*"     { capabilities = ["read"] }
path "secret/metadata/inventory/*" { capabilities = ["read", "list"] }
```

Data lives under `data/`, version history under `metadata/`. Getting this wrong produces a 403 on every
read, with nothing in the message pointing at the path.

Capabilities are `create`, `read`, `update`, `delete`, `list`, `sudo`, `deny`.
Default is deny; `deny` only exists to override a broader grant.

## Dynamic secrets — the thing that makes Vault different

A KV secret is a stored string. A *dynamic* secret is created on demand and dies
on schedule. Against our own Postgres:

```bash
vault write database/roles/readonly db_name=inventory-postgres \
  creation_statements="CREATE ROLE \"{{name}}\" WITH LOGIN PASSWORD '{{password}}' \
    VALID UNTIL '{{expiration}}'; GRANT SELECT ON ALL TABLES IN SCHEMA public TO \"{{name}}\";" \
  default_ttl=1m max_ttl=5m

vault read database/creds/readonly
# lease_id   database/creds/readonly/ZxDkgf...
# username   v-token-readonly-tjjHBRkk...-1790412058
# password   ...
```

That user is real:

```
psql -U v-token-readonly-...  →  "2 ürün okundu"
INSERT ...                    →  ERROR: permission denied for table products
vault lease revoke <lease_id> →  FATAL: role "v-token-readonly-..." does not exist
```

Created, used, limited to SELECT, then deleted by Vault. A leaked credential is
worth one minute, and the audit log records who asked for it.

## Kubernetes auth — no credential ships with the app

The chicken-and-egg problem of secret management: to read a secret you need a
credential, which is itself a secret. Kubernetes auth solves it with an identity
the platform already provides.

```
pod ── ServiceAccount token ──▶ Vault ── TokenReview ──▶ Kubernetes API
                                  │
                                  └── role match ──▶ token with policy, ttl 20m
```

The pod sends the token the kubelet already mounted at
`/var/run/secrets/kubernetes.io/serviceaccount/token`. Vault asks Kubernetes
whether it is valid, matches the ServiceAccount and namespace against a role, and
returns a short-lived token carrying that role's policies.

```bash
vault write auth/kubernetes/role/inventory-app \
  bound_service_account_names=inventory \
  bound_service_account_namespaces=inventory \
  token_policies=inventory-app token_ttl=20m
```

The binding is enforced, not decorative:

```
default SA    → {"errors":["service account name not authorized"]}
inventory SA  → policies [default inventory-app], ttl 1200s
```

In Go it is a few lines, because the SDK has a Kubernetes auth method built in:

```go
method, _ := auth.NewKubernetesAuth(cfg.Role)
secret, _ := client.Auth().Login(ctx, method)   // token stored on the client
key, _ := client.KVv2("secret").Get(ctx, "inventory/jwt")
```

`KVv2(...).Get` inserts the `data/` segment itself — the same trap as the policy,
handled for you if you use the typed helper instead of `Logical().Read`.

What ends up in the Deployment is only `VAULT_ADDR` and `VAULT_ROLE`. Neither is a
secret. Verified:

```
pod spec'te anahtarın DEĞERİ: 0 kez
```

## Reading once vs. watching

Our services read the signing key at startup and keep it. Rotating it needs a
rollout — the same as a changed Kubernetes Secret, since the chart rolls pods on a
Secret checksum.

The alternatives, for when that is not good enough:

- **Vault Agent injector**: a sidecar authenticates, writes the secret to a shared
  volume, and keeps it fresh. No application code at all, which is why most teams
  use it.
- **A token lifetime watcher in the app** (`api.NewLifetimeWatcher`): renews the
  Vault token and re-reads on a schedule. Needs the consumer — here the token
  issuer — to accept a key that can change underneath it.

## Writing an engine

See [the plugin's README](../plugins/vault-plugin-secrets-apikey/README.md) for
the details. The parts that matter:

- A plugin is a **separate process**, launched by Vault, speaking gRPC. Verified in
  the pod: `12 vault server`, `289 /vault/plugins/vault-plugin-secrets-apikey`.
- `framework.Backend` holds `Paths`, `Secrets`, `BackendType` and `Invalidate`.
  `logical.TypeLogical` makes it a secrets engine; `TypeCredential` would make it
  an auth method.
- `creds/<name>` is a **read that creates**, and `b.Secret(type).Response(data,
  internal)` is what attaches the lease.
- **`Revoke` is not optional.** Without it the lease expires inside Vault while the
  credential it issued keeps working.
- Registration takes a SHA256, so Vault will not launch a binary that changed
  since it was registered.

## Commands I keep reaching for

```bash
vault status
vault secrets list
vault auth list
vault policy read <name>
vault token lookup                       # what am I allowed to do
vault list sys/leases/lookup/<mount>/... # what is outstanding
vault lease renew  <lease_id>
vault lease revoke <lease_id>
vault plugin list secret
```

## Out of scope

Not covered by this project:

- Unsealing a real Vault (Shamir shares, auto-unseal with a cloud KMS)
- Raft storage, HA and performance replication
- Audit devices — enabling one and reading it
- Transit engine (encryption as a service)
- Namespaces (Enterprise)
