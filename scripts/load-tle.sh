#!/usr/bin/env bash
# Downloads a public TLE group from CelesTrak and loads it into orbit-api running in Kubernetes.
# Use this when pods can't reach the internet themselves (TLE_SOURCE_URL handles the other case).
#
#   scripts/load-tle.sh [group]      # default group: active (~15k objects)
set -euo pipefail
GROUP="${1:-active}"
NS="${NAMESPACE:-dispatch}"
PORT="${PORT:-18080}"
tmp="$(mktemp -d)"
trap 'kill "${pf:-}" 2>/dev/null || true; rm -rf "$tmp"' EXIT

echo "downloading CelesTrak group '$GROUP'..."
curl -fsSL "https://celestrak.org/NORAD/elements/gp.php?GROUP=${GROUP}&FORMAT=tle" -o "$tmp/tle.txt"
echo "$(($(wc -l < "$tmp/tle.txt") / 3)) element sets downloaded"

kubectl -n "$NS" port-forward svc/orbit-api "$PORT:8080" >/dev/null 2>&1 &
pf=$!
for _ in $(seq 30); do curl -fs "localhost:$PORT/actuator/health" >/dev/null && break; sleep 1; done

curl -fsS -X POST -H 'Content-Type: text/plain' --data-binary "@$tmp/tle.txt" "localhost:$PORT/api/admin/tle"
echo
