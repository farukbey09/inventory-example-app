#!/usr/bin/env bash
#
# Smoke test against a running product-service. It signs in through auth-service to
# get a real token, so this also proves the two services agree on the JWT.
#
# Usage: scripts/smoke.sh [base-url] [auth-url]

set -Eeuo pipefail

BASE_URL="${1:-http://localhost:8083}"
AUTH_URL="${2:-http://localhost:8082}"

pass=0
fail=0

red()   { printf '\033[31m%s\033[0m' "$1"; }
green() { printf '\033[32m%s\033[0m' "$1"; }

ok()  { printf '  %s %s\n' "$(green '✓')" "$1"; pass=$((pass + 1)); }
bad() { printf '  %s %s\n' "$(red '✗')" "$1"; fail=$((fail + 1)); }

request() {
  local method="$1" path="$2" body="${3:-}" auth="${4:-$AUTH_HEADER}"
  local args=(-sS -w '\n%{http_code}' -X "$method" "$BASE_URL$path")
  [[ -n "$body" ]] && args+=(-H 'Content-Type: application/json' -d "$body")
  [[ -n "$auth" ]] && args+=(-H "Authorization: $auth")
  curl "${args[@]}"
}

# expect DESCRIPTION STATUS METHOD PATH [BODY] [AUTH] — body lands in LAST_BODY.
expect() {
  local desc="$1" want="$2" method="$3" path="$4" body="${5:-}" auth="${6:-$AUTH_HEADER}"
  local response status

  response=$(request "$method" "$path" "$body" "$auth")
  status="${response##*$'\n'}"
  LAST_BODY="${response%$'\n'*}"

  if [[ "$status" == "$want" ]]; then
    ok "$desc ($status)"
  else
    printf '  %s %s — want %s, got %s\n      %s\n' "$(red '✗')" "$desc" "$want" "$status" "$LAST_BODY"
    fail=$((fail + 1))
  fi
}

field() {
  printf '%s' "$LAST_BODY" | python3 -c "import json,sys; print(json.load(sys.stdin)$1)"
}

assert() {
  local desc="$1" got="$2" want="$3"
  if [[ "$got" == "$want" ]]; then ok "$desc ($got)"; else bad "$desc — want $want, got $got"; fi
}

RUN_ID="$RANDOM$RANDOM"
SKU="SMOKE-$RUN_ID"
# tr rather than $SKU_LOWER: that expansion needs bash 4, macOS ships 3.2.
SKU_LOWER=$(printf '%s' "$SKU" | tr '[:upper:]' '[:lower:]')

echo "product-service smoke test → $BASE_URL (auth: $AUTH_URL)"

echo
echo "probes"
AUTH_HEADER=""
expect "GET /healthz is 200" 200 GET /healthz
expect "GET /readyz is 200"  200 GET /readyz

echo
echo "authentication"
# Every /products route must refuse an unauthenticated caller.
expect "GET /products without a token is 401"  401 GET /products
expect "POST /products without a token is 401" 401 POST /products '{"sku":"X","name":"X"}'
expect "garbage token is 401"                  401 GET /products '' 'Bearer not.a.token'

TOKEN=$(curl -sS -X POST "$AUTH_URL/auth/register" -H 'Content-Type: application/json' \
  -d "{\"email\":\"product-$RUN_ID@example.com\",\"name\":\"Smoke\",\"password\":\"correct-horse-1\"}" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])')
if [[ -n "$TOKEN" ]]; then ok "got a token from auth-service"; else bad "could not get a token"; exit 1; fi
AUTH_HEADER="Bearer $TOKEN"

echo
echo "create"
expect "POST /products is 201" 201 POST /products \
  "{\"sku\":\"  $SKU_LOWER  \",\"name\":\"  Smoke Widget  \",\"description\":\"d\",\"stock\":10}"
assert "sku is upper-cased" "$(field "['sku']")" "$SKU"
assert "name is trimmed"    "$(field "['name']")" "Smoke Widget"
assert "stock as given"     "$(field "['stock']")" "10"
ID=$(field "['id']")

expect "duplicate sku is 409"   409 POST /products "{\"sku\":\"$SKU\",\"name\":\"Other\"}"
expect "empty sku is 422"       422 POST /products '{"sku":"","name":"X"}'
expect "sku with a space is 422" 422 POST /products '{"sku":"A B","name":"X"}'
expect "negative stock is 422"  422 POST /products "{\"sku\":\"NEG-$RUN_ID\",\"name\":\"X\",\"stock\":-1}"
expect "unknown json field is 400" 400 POST /products "{\"sku\":\"T-$RUN_ID\",\"nmae\":\"X\"}"

echo
echo "read and update"
expect "GET /products/{id} is 200" 200 GET "/products/$ID"
expect "GET /products is 200"      200 GET "/products?limit=9999"
assert "limit is clamped"          "$(field "['limit']")" "100"
expect "non-uuid id is 400"        400 GET "/products/not-a-uuid"
expect "unknown uuid is 404"       404 GET "/products/11111111-1111-1111-1111-111111111111"

expect "PATCH name only is 200"    200 PATCH "/products/$ID" '{"name":"Renamed Widget"}'
assert "name changed"              "$(field "['name']")" "Renamed Widget"
assert "stock untouched by PATCH"  "$(field "['stock']")" "10"
# stock has no field on the update DTO, so it can only move through a movement.
expect "PATCH stock is rejected"   400 PATCH "/products/$ID" '{"stock":999}'

echo
echo "stock movements"
expect "movement in is 201"  201 POST "/products/$ID/movements" '{"kind":"in","quantity":5,"note":"delivery"}'
assert "stock_after = 15"    "$(field "['stock_after']")" "15"
expect "movement out is 201" 201 POST "/products/$ID/movements" '{"kind":"out","quantity":3}'
assert "stock_after = 12"    "$(field "['stock_after']")" "12"

expect "overselling is 409"       409 POST "/products/$ID/movements" '{"kind":"out","quantity":1000}'
expect "zero quantity is 422"     422 POST "/products/$ID/movements" '{"kind":"in","quantity":0}'
expect "unknown kind is 422"      422 POST "/products/$ID/movements" '{"kind":"sideways","quantity":1}'
expect "movement on unknown product is 404" 404 POST "/products/11111111-1111-1111-1111-111111111111/movements" \
  '{"kind":"in","quantity":1}'

expect "GET movements is 200" 200 GET "/products/$ID/movements"
assert "two movements recorded" "$(field "['total']")" "2"
assert "newest first"           "$(field "['items'][0]['kind']")" "out"
# The actor comes from the token, never from the request body.
assert "movement is attributed"  "$(test -n "$(field "['items'][0]['actor_id']")" && echo yes)" "yes"

echo
echo "concurrent stock (the real test)"
# Set stock to exactly 20, then fire 40 parallel "out 1" requests. With a correct
# atomic guard exactly 20 succeed and stock lands on 0. A read-then-write
# implementation would oversell here and leave stock negative — or crash on the
# CHECK constraint.
RACE_SKU="RACE-$RUN_ID"
expect "create race product with stock 20" 201 POST /products \
  "{\"sku\":\"$RACE_SKU\",\"name\":\"Race Widget\",\"stock\":20}"
RACE_ID=$(field "['id']")

codes=$(seq 1 40 | xargs -P 40 -I{} curl -sS -o /dev/null -w '%{http_code}\n' \
  -X POST "$BASE_URL/products/$RACE_ID/movements" \
  -H 'Content-Type: application/json' -H "Authorization: $AUTH_HEADER" \
  -d '{"kind":"out","quantity":1}')

created=$(printf '%s\n' "$codes" | grep -c '^201$' || true)
conflict=$(printf '%s\n' "$codes" | grep -c '^409$' || true)

assert "exactly 20 movements succeeded" "$created" "20"
assert "the other 20 got 409"           "$conflict" "20"

expect "final stock is readable" 200 GET "/products/$RACE_ID"
assert "stock landed on 0 (no overselling)" "$(field "['stock']")" "0"

expect "movement history is complete" 200 GET "/products/$RACE_ID/movements?limit=100"
assert "20 movements recorded"        "$(field "['total']")" "20"

echo
echo "delete"
expect "DELETE is 204"          204 DELETE "/products/$ID"
expect "GET after delete is 404" 404 GET "/products/$ID"
# ON DELETE CASCADE takes the history with the product.
expect "movements after delete is 404" 404 GET "/products/$ID/movements"

echo
if (( fail == 0 )); then
  printf '%s %d checks passed\n' "$(green 'PASS')" "$pass"
  exit 0
fi
printf '%s %d passed, %d failed\n' "$(red 'FAIL')" "$pass" "$fail"
exit 1
