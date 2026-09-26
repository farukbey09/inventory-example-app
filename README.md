# Inventory

[![CI](https://github.com/farukbey09/inventory-example-app/actions/workflows/ci.yml/badge.svg)](https://github.com/farukbey09/inventory-example-app/actions/workflows/ci.yml)

A small inventory system in Go: three services, a React frontend, and enough
production plumbing to be worth reading — graceful shutdown, structured logs,
Kubernetes probes, correlation ids across service boundaries, race-free stock
updates, and a custom HashiCorp Vault secrets engine.

It runs three ways: Docker Compose for a quick look, a local Kubernetes cluster
for the real thing, and a Vite dev server for frontend work.

## Quick start

```bash
docker compose up -d --build
open http://localhost:3000
```

Register an account, add a product, then move stock in and out.

```bash
docker compose logs -f auth-service
docker compose down       # stop, keep the data
docker compose down -v    # stop and throw the database away
```

## Layout

```
server/
├── user-service/      users, bcrypt password storage, credential verification
├── auth-service/      register/login, HS256 access tokens
└── product-service/   products, stock movements, audit trail
web/                   React + TypeScript SPA, served by nginx
plugins/
└── vault-plugin-secrets-apikey/   a custom Vault secrets engine
deploy/
├── helm/inventory/    the Helm chart that deploys everything
├── kind/              local Kubernetes cluster definition
└── vault/             Vault configuration script
docs/                  troubleshooting notes and Vault notes
compose.yaml           the whole system on one machine
```

| Service | Port | Database | Depends on |
| --- | --- | --- | --- |
| user-service | 8081 | `users` | Postgres |
| auth-service | 8082 | — | user-service |
| product-service | 8083 | `products` | Postgres |
| web (nginx) | 3000 | — | auth, product |

The browser only ever talks to **one origin**. nginx serves the SPA and proxies
`/api/auth/*`, `/api/products/*` and `/api/users/*` to the services — the same job
the Kubernetes Ingress does — which is why no service needs CORS in either setup.
`/internal/*` is deliberately not proxied: those endpoints are for
service-to-service calls only.

## Architecture

Every service follows the same hexagonal (ports and adapters) layout:

```
internal/
├── domain/                 entities and invariants — depends on nothing
├── app/                    use cases
│   └── port/               interfaces: what the service offers and needs
├── adapter/
│   ├── inbound/http/        Fiber: routes, DTOs, error→status mapping
│   └── outbound/            Postgres, bcrypt, JWT, Vault, HTTP clients
└── config/                 environment, as a struct with tags
cmd/server/main.go          the composition root: the only file that knows
                            every concrete type
```

The payoff is concrete: the HTTP layer was rewritten from `net/http` to Fiber
without touching a line of `domain` or `app`, and the use-case tests never
changed because they are written against ports, not against HTTP.

Each service owns its own `go.mod`, so it builds, tests and deploys on its own.

## Per-service commands

Each service has its own Makefile — run `make` in its directory for the list.

```bash
cd server/product-service
make check      # fmt-check + vet + test
make up         # database + image + container
make smoke      # end-to-end API test
make down
```

The smoke tests are HTTP-level contract checks against a running service: 29 for
user-service, 22 for auth-service, 46 for product-service. The unit tests
(`make test`) need no database — the ports are small enough to fake.

## Frontend development

```bash
cd web
npm install
npm run dev     # http://localhost:5173
```

The Vite dev server proxies `/api/*` to the services on ports 8081–8083, so the
dev and container setups behave the same way.

## Kubernetes

A local cluster, no cloud account and no registry:

```bash
kind create cluster --config deploy/kind/cluster.yaml

# Images go straight to the nodes — no push, no pull secrets.
for s in user auth product; do docker build -t inventory/$s-service:dev server/$s-service; done
docker build -t inventory/web:dev web
for i in user-service auth-service product-service web; do
  kind load docker-image inventory/$i:dev --name inventory
done

helm install inventory deploy/helm/inventory -n inventory --create-namespace --wait
open http://localhost:8080
```

The cluster is 1 control-plane + 2 workers, so pods actually spread across nodes.
kind forwards host port 8080 into the Ingress, which stands in for the cloud
LoadBalancer it does not have.

`deploy/helm/inventory` generates all four Deployments from one template
(`templates/services.yaml`) looping over `.Values.services`, so probe settings,
security context and rollout strategy cannot drift between services. Postgres is a
StatefulSet with a `volumeClaimTemplate`; credentials live in a Secret and are
referenced with `secretKeyRef`, never in a ConfigMap.

The autoscaler needs `metrics-server` (with `--kubelet-insecure-tls` on kind) and
the Ingress needs `ingress-nginx`; both install with Helm.

## Vault

In Kubernetes the JWT signing key is not in a Secret. auth-service and
product-service authenticate to Vault with their ServiceAccount and read it:

```bash
helm install vault hashicorp/vault -n vault --create-namespace \
  --set server.dev.enabled=true --set injector.enabled=false
./deploy/vault/bootstrap.sh
```

What ships in the Deployment is `VAULT_ADDR` and `VAULT_ROLE` — neither is a
secret. The pod proves who it is with the token the kubelet already mounts, Vault
validates it against the Kubernetes API, and returns a 20-minute token carrying
only the `inventory-app` policy. A pod with any other ServiceAccount is refused
with `service account name not authorized`.

`plugins/vault-plugin-secrets-apikey` is a custom secrets engine: it issues
short-lived API keys against named roles, with working renew and revoke callbacks.
Vault runs it as a separate process over gRPC.

```bash
cd plugins/vault-plugin-secrets-apikey
make test      # in-memory, no Vault server needed
make deploy    # bake into a Vault image, reload, reconfigure
make demo
```

## Decisions worth knowing

**Stock changes are race-free at the database.** The guard lives in the `WHERE`
clause, so checking and changing stock is one statement:

```sql
UPDATE products SET stock = stock + $delta
 WHERE id = $1 AND stock + $delta >= 0
RETURNING stock
```

Reading the stock in Go and writing it back would leave a window where concurrent
requests all see enough stock and oversell. The product-service smoke test proves
it: 40 parallel "ship one" requests against stock 20 produce exactly 20 successes,
20 conflicts, and a final stock of 0.

**Stock never moves without an audit row.** The update DTO has no `stock` field,
so the only path is a movement, and every movement records who made it — taken
from the verified token, never from the request body.

**`/healthz` does not touch the database, `/readyz` does.** A liveness probe that
checked Postgres would restart every healthy pod the moment the database blinked.
Readiness failing pulls a pod out of the Service endpoints instead, which is the
correct response.

**An unreachable dependency is a 503, not a 401.** When user-service is down,
auth-service answers `503 Service Unavailable` with `Retry-After` rather than
claiming the password was wrong — the credentials were never checked.

**Retries only where they are safe.** auth-service retries credential
verification (it changes nothing) with exponential backoff and jitter, but never
retries user creation: `POST /users` is not idempotent, so a retry after a timeout
could create the account twice.

**Tokens are verified locally.** product-service shares a secret with
auth-service and verifies signatures itself, so no request costs a round trip.
`jwt.WithValidMethods` pins HS256 — without it a token forged with `alg=none`
would be handed to the HMAC key.

**Images are distroless and non-root.** No shell, no package manager: 15 MB for a
Go service, of which ~10 MB is the binary. Debugging uses `kubectl debug` and an
ephemeral container rather than `exec`ing a shell.

## Configuration

Every service reads its configuration from environment variables declared as
struct tags, and reports all problems in one error rather than one per restart.
Copy `.env.example` to `.env` to override the Compose defaults.

`JWT_SECRET` is shared by auth-service (which signs) and product-service (which
verifies). In Kubernetes it comes from Vault instead.

## Continuous integration

Three jobs, in order:

```
go   ──┐
       ├──▶  package
web  ──┘
```

**go** checks every module in turn — `gofmt`, `go vet`, `go build`, and the tests
under the race detector — by running the same `make check` used locally, so a
green pipeline and a green laptop mean the same thing.

**web** installs from the lockfile and builds, which type-checks first.

**package** runs only if both passed: it lints and renders the Helm chart, then
builds all four images. Building an image from a commit whose tests failed would
produce an artefact nobody should use. Images are pushed to `ghcr.io` only for
`v*` tags — nothing consumes a per-commit image.

Nothing is path-filtered. The services share no code but do share contracts:
auth-service parses user-service's responses, and product-service must agree with
auth-service on the token claims. A path filter sees which files changed, not
which contract broke.

## Further reading

- [docs/troubleshooting-lab.md](docs/troubleshooting-lab.md) — failures produced
  on purpose against the cluster (ImagePullBackOff, Pending, OOM kills,
  CrashLoopBackOff) with the command that found each cause.
- [docs/vault-notes.md](docs/vault-notes.md) — the KV v2 policy trap, dynamic
  PostgreSQL credentials proven end to end, and what dev mode hides about sealing
  and storage.
