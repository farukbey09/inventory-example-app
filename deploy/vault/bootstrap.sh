#!/usr/bin/env bash
#
# Configure the dev-mode Vault in the kind cluster.
#
# Everything here lives in memory: `server.dev.enabled=true` uses the inmem
# storage backend, so restarting the pod wipes all of it. That is exactly why this
# is a script — and why production uses Raft storage, real unseal keys, and does
# not hand out a root token.
#
#   ./deploy/vault/bootstrap.sh

set -Eeuo pipefail

NAMESPACE="${VAULT_NAMESPACE:-vault}"
POD="${VAULT_POD:-vault-0}"
APP_NAMESPACE="${APP_NAMESPACE:-inventory}"
SERVICE_ACCOUNT="${SERVICE_ACCOUNT:-inventory}"
SIGNING_KEY="${SIGNING_KEY:-vault-issued-secret-at-least-32-bytes-long}"
POSTGRES_PASSWORD="${POSTGRES_PASSWORD:-change-me}"

green() { printf '\033[32m%s\033[0m\n' "$1"; }

vault_exec() {
  kubectl -n "$NAMESPACE" exec -i "$POD" -- sh -c "VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=root $*"
}

kubectl -n "$NAMESPACE" wait --for=condition=ready "pod/$POD" --timeout=180s >/dev/null

green "1/5  Kubernetes auth"
vault_exec vault auth enable kubernetes 2>/dev/null || echo "     (already enabled)"
# Vault validates incoming ServiceAccount tokens against the Kubernetes API using
# its own pod identity, so no extra credential is configured here.
vault_exec 'vault write auth/kubernetes/config kubernetes_host="https://$KUBERNETES_PORT_443_TCP_ADDR:443"' >/dev/null

green "2/5  Policy and role"
kubectl -n "$NAMESPACE" exec -i "$POD" -- sh -c 'VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=root vault policy write inventory-app -' <<'EOF' >/dev/null
# KV v2 keeps data under data/ and versions under metadata/. A policy written
# against secret/inventory/* matches neither and produces a 403.
path "secret/data/inventory/*" {
  capabilities = ["read"]
}

path "secret/metadata/inventory/*" {
  capabilities = ["read", "list"]
}
EOF

vault_exec vault write auth/kubernetes/role/inventory-app \
  "bound_service_account_names=$SERVICE_ACCOUNT" \
  "bound_service_account_namespaces=$APP_NAMESPACE" \
  token_policies=inventory-app \
  token_ttl=20m >/dev/null

green "3/5  JWT signing key"
vault_exec vault kv put secret/inventory/jwt "signing_key=$SIGNING_KEY" >/dev/null

green "4/5  Database secrets engine (dynamic PostgreSQL credentials)"
vault_exec vault secrets enable database 2>/dev/null || echo "     (already enabled)"
vault_exec vault write database/config/inventory-postgres \
  plugin_name=postgresql-database-plugin \
  allowed_roles="readonly" \
  "connection_url=postgresql://{{username}}:{{password}}@inventory-postgres.${APP_NAMESPACE}.svc.cluster.local:5432/products?sslmode=disable" \
  username="inventory" \
  "password=$POSTGRES_PASSWORD" >/dev/null
vault_exec vault write database/roles/readonly \
  db_name=inventory-postgres \
  'creation_statements="CREATE ROLE \"{{name}}\" WITH LOGIN PASSWORD '"'"'{{password}}'"'"' VALID UNTIL '"'"'{{expiration}}'"'"'; GRANT SELECT ON ALL TABLES IN SCHEMA public TO \"{{name}}\";"' \
  default_ttl="1m" \
  max_ttl="5m" >/dev/null

green "5/5  Custom apikey secrets engine"
if vault_exec vault secrets list 2>/dev/null | grep -q '^apikey/'; then
  echo "     (already mounted)"
else
  # The plugin is baked into the image and auto-registered by -dev-plugin-dir.
  vault_exec vault secrets enable -path=apikey vault-plugin-secrets-apikey >/dev/null
fi
vault_exec vault write apikey/config key_prefix=inv max_ttl=12h >/dev/null
vault_exec vault write apikey/roles/inventory-reader \
  scopes="products:read,products:list" \
  ttl=5m \
  max_ttl=1h >/dev/null

green "done"
echo
vault_exec vault secrets list | grep -E 'Path|apikey|database|secret/'
