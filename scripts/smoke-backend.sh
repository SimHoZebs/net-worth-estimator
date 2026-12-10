#!/usr/bin/env bash
# Canned backend smoke: healthz -> financial-model summaries -> sync probe -> credential.
# Usage: [BASE_URL=http://localhost:8787] smoke-backend.sh [--help]
# Fails on any unexpected status; an unconfigured SimpleFIN sync (HTTP 503 on
# the sync probe) is an expected pass and says so explicitly. NOTE:
# POST /v1/sync/simplefin returns 503 when the backend has no SimpleFIN sync
# configured.
set -euo pipefail

if [ "${1:-}" = "--help" ] || [ "${1:-}" = "-h" ]; then
	echo "Usage: [BASE_URL=http://localhost:8787] smoke-backend.sh"
	echo "Canned smoke against a running backend; fails on any unexpected status."
	echo "An unconfigured SimpleFIN sync (HTTP 503 on the sync probe) is an expected pass."
	exit 0
fi

. "$(dirname "$0")/lib/dev-tmp.sh"

base="${BASE_URL:-http://localhost:8787}"
: "${COOKIE_FILE:?Set COOKIE_FILE to a private disposable owner-session cookie jar}"
: "${RESOURCE_ID:?Set RESOURCE_ID from session discovery}"
: "${PUBLIC_ORIGIN:?Set PUBLIC_ORIGIN to the configured frontend origin}"
for cmd in curl node; do
	if ! command -v "$cmd" >/dev/null 2>&1; then
		echo "error: '$cmd' not found on PATH." >&2
		exit 127
	fi
done

tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT

# request <METHOD> <path> : curls into $tmp, prints body on non-200, fails.
request() {
	local method="$1" path="$2" code
	code="$(curl -sS --cookie "$COOKIE_FILE" -H "Waypoint-Resource: $RESOURCE_ID" \
		-H "Origin: $PUBLIC_ORIGIN" -o "$tmp" -w '%{http_code}' -X "$method" "$base$path")"
	if [ "$code" != "200" ]; then
		echo "FAIL $method $path -> HTTP $code" >&2
		cat "$tmp" >&2
		exit 1
	fi
	echo "ok $method $path -> HTTP 200"
}

request GET "/healthz"
echo "healthz body: $(cat "$tmp")"

request GET "/v1/financial-model"
node --input-type=module -e '
  let data = "";
  for await (const chunk of process.stdin) data += chunk;
  const body = JSON.parse(data);
  process.stdout.write(`model: ${body.model.accounts.length} accounts, ${body.model.transactions.length} transactions, ${body.model.checkpoints.length} checkpoints, ${body.issues.length} issues\n`);
' < "$tmp"

# SimpleFIN sync stays unconfigured until a key is connected through
# POST /v1/sync/simplefin/credential (setup token or access URL). Probing the
# trigger while unconfigured returns 503: that is the expected pass below,
# not a failure. Connect a key for a run that actually syncs.
probe_sync() {
	local code
	code="$(curl -sS --cookie "$COOKIE_FILE" -H "Waypoint-Resource: $RESOURCE_ID" \
		-H "Origin: $PUBLIC_ORIGIN" -o "$tmp" -w '%{http_code}' -X POST "$base/v1/sync/simplefin")"
	if [ "$code" = "200" ]; then
		echo "ok POST /v1/sync/simplefin -> HTTP 200"
	elif [ "$code" = "503" ]; then
		echo "ok POST /v1/sync/simplefin -> HTTP 503 (expected: sync unconfigured; connect a key through POST /v1/sync/simplefin/credential to enable sync)"
	else
		echo "FAIL POST /v1/sync/simplefin -> HTTP $code" >&2
		cat "$tmp" >&2
		exit 1
	fi
}
probe_sync
request GET "/v1/sync/simplefin/credential"
node --input-type=module -e '
  let data = "";
  for await (const chunk of process.stdin) data += chunk;
  const body = JSON.parse(data);
  process.stdout.write(`credential: ${typeof body === "string" ? body : JSON.stringify(body)}\n`);
' < "$tmp"
