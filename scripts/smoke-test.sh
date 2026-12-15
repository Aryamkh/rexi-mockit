#!/usr/bin/env bash
set -euo pipefail

image="${1:-ghcr.io/aryamkh/rexi-mockit:v1}"
port="${SMOKE_PORT:-18080}"
name="rexi-mockit-smoke-$$"
tmp="$(mktemp -d)"

cleanup() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  rm -rf "$tmp"
}
trap cleanup EXIT

fail() {
  echo "smoke test failed: $*" >&2
  docker logs "$name" >&2 || true
  exit 1
}

docker run --detach --name "$name" --publish "127.0.0.1:${port}:8080" "$image" >/dev/null

ready=0
for _ in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:${port}/" >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 0.5
done
[ "$ready" = "1" ] || fail "container did not become ready"

code="$(curl -sS -o "$tmp/default.json" -w '%{http_code}' "http://127.0.0.1:${port}/hello?x=1")"
[ "$code" = "200" ] || fail "default request returned $code, expected 200"
grep -q '"path": "/hello"' "$tmp/default.json" || fail "default response is not the request echo"
grep -q '"query"' "$tmp/default.json" || fail "echo is missing query details"

code="$(curl -sS -o "$tmp/forbidden.txt" -w '%{http_code}' -H 'X_headers_example: miow' "http://127.0.0.1:${port}/anything")"
[ "$code" = "403" ] || fail "X_headers_example request returned $code, expected 403"
[ "$(cat "$tmp/forbidden.txt")" = "sum custom log as a response text" ] || fail "unexpected 403 response body"

code="$(curl -sS -o "$tmp/failure.txt" -w '%{http_code}' "http://127.0.0.1:${port}/api/v1/test")"
[ "$code" = "500" ] || fail "/api/v1/test returned $code, expected 500"
[ "$(cat "$tmp/failure.txt")" = "Miow" ] || fail "unexpected 500 response body"

sleep 1
docker logs "$name" > "$tmp/logs"
grep -Fq '"msg":"Miow"' "$tmp/logs" || fail "stdout is missing the Miow rule log"
grep -Fq '"msg":"sum custom log as a response text"' "$tmp/logs" || fail "stdout is missing the custom rule log"

echo "smoke test passed: $image"
