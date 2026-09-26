#!/usr/bin/env bash
#
# Smoke test against a running auth-service. Usage: scripts/smoke.sh [base-url]

set -Eeuo pipefail

BASE_URL="${1:-http://localhost:8082}"

pass=0
fail=0

red()   { printf '\033[31m%s\033[0m' "$1"; }
green() { printf '\033[32m%s\033[0m' "$1"; }

request() {
  local method="$1" path="$2" body="${3:-}" auth="${4:-}"
  local args=(-sS -w '\n%{http_code}' -X "$method" "$BASE_URL$path")
  [[ -n "$body" ]] && args+=(-H 'Content-Type: application/json' -d "$body")
  [[ -n "$auth" ]] && args+=(-H "Authorization: $auth")
  curl "${args[@]}"
}

# expect DESCRIPTION STATUS METHOD PATH [BODY] [AUTH] — body lands in LAST_BODY.
expect() {
  local desc="$1" want="$2" method="$3" path="$4" body="${5:-}" auth="${6:-}"
  local response status

  response=$(request "$method" "$path" "$body" "$auth")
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

field() {
  printf '%s' "$LAST_BODY" | python3 -c "import json,sys; d=json.load(sys.stdin); print(d$1)"
}

assert() {
  local desc="$1" got="$2" want="$3"
  if [[ "$got" == "$want" ]]; then
    printf '  %s %s (%s)\n' "$(green '✓')" "$desc" "$got"
    pass=$((pass + 1))
  else
    printf '  %s %s — want %q, got %q\n' "$(red '✗')" "$desc" "$want" "$got"
    fail=$((fail + 1))
  fi
}

RUN_ID="$RANDOM$RANDOM"
EMAIL="auth-$RUN_ID@example.com"
PASSWORD='correct-horse-1'

echo "auth-service smoke test → $BASE_URL"

echo
echo "probes"
expect "GET /healthz is 200"                200 GET /healthz
expect "GET /readyz is 200 (user-service reachable)" 200 GET /readyz

echo
echo "register"
expect "POST /auth/register is 201"         201 POST /auth/register \
  "{\"email\":\"$EMAIL\",\"name\":\"Auth Smoke\",\"password\":\"$PASSWORD\"}"
assert "token type is Bearer"               "$(field "['token_type']")" "Bearer"
assert "user e-mail echoed"                 "$(field "['user']['email']")" "$EMAIL"
TOKEN=$(field "['access_token']")
USER_ID=$(field "['user']['id']")
if [[ -n "$TOKEN" && "$TOKEN" == *.*.* ]]; then
  printf '  %s access token looks like a JWT\n' "$(green '✓')"; pass=$((pass + 1))
else
  printf '  %s access token is not a JWT: %q\n' "$(red '✗')" "$TOKEN"; fail=$((fail + 1))
fi

expect "duplicate registration is 409"      409 POST /auth/register \
  "{\"email\":\"$EMAIL\",\"name\":\"Other\",\"password\":\"$PASSWORD\"}"

# user-service owns the password policy; its 422 must surface through here.
expect "weak password is 422"               422 POST /auth/register \
  "{\"email\":\"weak-$RUN_ID@example.com\",\"name\":\"W\",\"password\":\"short1\"}"

echo
echo "login"
expect "correct credentials is 200"         200 POST /auth/login \
  "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}"
assert "same user id as registration"       "$(field "['user']['id']")" "$USER_ID"
LOGIN_TOKEN=$(field "['access_token']")

expect "wrong password is 401"              401 POST /auth/login \
  "{\"email\":\"$EMAIL\",\"password\":\"wrong-password-9\"}"
# Must be indistinguishable from a wrong password.
expect "unknown account is also 401"        401 POST /auth/login \
  "{\"email\":\"nobody-$RUN_ID@example.com\",\"password\":\"$PASSWORD\"}"
expect "missing password is 422"            422 POST /auth/login \
  "{\"email\":\"$EMAIL\",\"password\":\"\"}"
expect "unknown json field is 400"          400 POST /auth/login \
  "{\"emial\":\"$EMAIL\",\"password\":\"$PASSWORD\"}"

echo
echo "token validation"
expect "GET /auth/me with token is 200"     200 GET /auth/me "" "Bearer $LOGIN_TOKEN"
assert "identity from token"                "$(field "['id']")" "$USER_ID"

expect "no header is 401"                   401 GET /auth/me
expect "malformed header is 401"            401 GET /auth/me "" "$LOGIN_TOKEN"
expect "wrong scheme is 401"                401 GET /auth/me "" "Basic dXNlcjpwYXNz"
expect "garbage token is 401"               401 GET /auth/me "" "Bearer not.a.token"
# Signature tampering: flip the last character of the payload segment.
TAMPERED="${LOGIN_TOKEN%?}$([[ "${LOGIN_TOKEN: -1}" == "A" ]] && echo B || echo A)"
expect "tampered token is 401"              401 GET /auth/me "" "Bearer $TAMPERED"

echo
echo "unknown route"
expect "GET /nope is 404"                   404 GET /nope

echo
if (( fail == 0 )); then
  printf '%s %d checks passed\n' "$(green 'PASS')" "$pass"
  exit 0
fi
printf '%s %d passed, %d failed\n' "$(red 'FAIL')" "$pass" "$fail"
exit 1
