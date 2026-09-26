#!/usr/bin/env bash
#
# Smoke test against a running user-service. Usage: scripts/smoke.sh [base-url]

set -Eeuo pipefail

BASE_URL="${1:-http://localhost:8081}"

pass=0
fail=0

red()   { printf '\033[31m%s\033[0m' "$1"; }
green() { printf '\033[32m%s\033[0m' "$1"; }

request() {
  local method="$1" path="$2" body="${3:-}"
  if [[ -n "$body" ]]; then
    curl -sS -w '\n%{http_code}' -X "$method" "$BASE_URL$path" \
      -H 'Content-Type: application/json' -d "$body"
  else
    curl -sS -w '\n%{http_code}' -X "$method" "$BASE_URL$path"
  fi
}

# expect DESCRIPTION STATUS METHOD PATH [BODY] — body lands in LAST_BODY.
expect() {
  local desc="$1" want="$2" method="$3" path="$4" body="${5:-}"
  local response status

  response=$(request "$method" "$path" "$body")
  status="${response##*$'\n'}"
  LAST_BODY="${response%$'\n'*}"

  if [[ "$status" == "$want" ]]; then
    printf '  %s %s (%s)\n' "$(green '✓')" "$desc" "$status"
    pass=$((pass + 1))
  else
    printf '  %s %s — want %s, got %s\n      %s\n' "$(red '✗')" "$desc" "$want" "$status" "$LAST_BODY"
    fail=$((fail + 1))
  fi
}

assert_field() {
  local desc="$1" field="$2" want="$3" got
  got=$(printf '%s' "$LAST_BODY" | python3 -c "import json,sys; print(json.load(sys.stdin)['$field'])")
  if [[ "$got" == "$want" ]]; then
    printf '  %s %s (%s)\n' "$(green '✓')" "$desc" "$got"
    pass=$((pass + 1))
  else
    printf '  %s %s — want %q, got %q\n' "$(red '✗')" "$desc" "$want" "$got"
    fail=$((fail + 1))
  fi
}

RUN_ID="$RANDOM$RANDOM"
EMAIL="smoke-$RUN_ID@example.com"
PASSWORD='correct-horse-1'

# Upper-cased through tr rather than $EMAIL_UPPER: that expansion needs bash 4, and
# macOS still ships bash 3.2 as /bin/bash.
EMAIL_UPPER=$(printf '%s' "$EMAIL" | tr '[:lower:]' '[:upper:]')

echo "user-service smoke test → $BASE_URL"

echo
echo "probes"
expect "GET /healthz is 200"                  200 GET /healthz
expect "GET /readyz is 200"                   200 GET /readyz

echo
echo "create"
expect "POST /users creates the user"         201 POST /users \
  "{\"email\":\"  $EMAIL_UPPER \",\"name\":\"  Smoke User  \",\"password\":\"$PASSWORD\"}"
assert_field "e-mail is lower-cased"          email "$EMAIL"
assert_field "name is trimmed"                name  "Smoke User"
ID=$(printf '%s' "$LAST_BODY" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')

if printf '%s' "$LAST_BODY" | grep -qi 'password'; then
  printf '  %s response body mentions a password field\n' "$(red '✗')"; fail=$((fail + 1))
else
  printf '  %s response body carries no password field\n' "$(green '✓')"; pass=$((pass + 1))
fi

echo
echo "validation"
expect "duplicate e-mail (other case) is 409"  409 POST /users \
  "{\"email\":\"$EMAIL\",\"name\":\"Other\",\"password\":\"$PASSWORD\"}"
expect "weak password is 422"                  422 POST /users \
  "{\"email\":\"weak-$RUN_ID@example.com\",\"name\":\"W\",\"password\":\"short1\"}"
expect "malformed e-mail is 422"               422 POST /users \
  "{\"email\":\"not-an-email\",\"name\":\"W\",\"password\":\"$PASSWORD\"}"
expect "unknown json field is 400"             400 POST /users \
  "{\"email\":\"typo-$RUN_ID@example.com\",\"nmae\":\"W\",\"password\":\"$PASSWORD\"}"
expect "empty body is 400"                     400 POST /users ''
expect "non-uuid id is 400"                    400 GET "/users/not-a-uuid"
expect "unknown uuid is 404"                   404 GET "/users/11111111-1111-1111-1111-111111111111"

echo
echo "read"
expect "GET /users/{id} is 200"                200 GET "/users/$ID"
expect "GET /users is 200"                     200 GET "/users?limit=9999"
assert_field "limit is clamped to the maximum" limit 100
expect "GET /users without a limit is 200"     200 GET "/users"
assert_field "default limit applies"           limit 20

echo
echo "update"
expect "PATCH name only is 200"                200 PATCH "/users/$ID" '{"name":"Renamed User"}'
assert_field "name changed"                    name  "Renamed User"
assert_field "e-mail untouched"                email "$EMAIL"

echo
echo "credential verification"
expect "correct password is 200"               200 POST /internal/users/verify \
  "{\"email\":\"$EMAIL_UPPER\",\"password\":\"$PASSWORD\"}"
expect "wrong password is 401"                 401 POST /internal/users/verify \
  "{\"email\":\"$EMAIL\",\"password\":\"wrong-password-9\"}"
# Must be indistinguishable from a wrong password.
expect "unknown account is also 401"           401 POST /internal/users/verify \
  "{\"email\":\"nobody-$RUN_ID@example.com\",\"password\":\"$PASSWORD\"}"
expect "malformed e-mail is also 401"          401 POST /internal/users/verify \
  "{\"email\":\"not-an-email\",\"password\":\"$PASSWORD\"}"

echo
echo "correlation id"
echoed=$(curl -sS -D - -o /dev/null "$BASE_URL/healthz" -H 'X-Request-Id: smoke-trace-123' \
  | tr -d '\r' | awk 'tolower($1) == "x-request-id:" { print $2 }')
if [[ "$echoed" == "smoke-trace-123" ]]; then
  printf '  %s inbound X-Request-Id is preserved\n' "$(green '✓')"; pass=$((pass + 1))
else
  printf '  %s X-Request-Id — want %q, got %q\n' "$(red '✗')" "smoke-trace-123" "$echoed"; fail=$((fail + 1))
fi

echo
echo "delete"
expect "DELETE /users/{id} is 204"             204 DELETE "/users/$ID"
expect "GET after delete is 404"               404 GET "/users/$ID"
expect "DELETE again is 404"                   404 DELETE "/users/$ID"

echo
if (( fail == 0 )); then
  printf '%s %d checks passed\n' "$(green 'PASS')" "$pass"
  exit 0
fi
printf '%s %d passed, %d failed\n' "$(red 'FAIL')" "$pass" "$fail"
exit 1
