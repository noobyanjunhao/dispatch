#!/usr/bin/env bash
# Downloads a public TLE group from CelesTrak and loads it into orbit-api running in Kubernetes.
# Use this when pods can't reach the internet themselves (TLE_SOURCE_URL handles the other case).
#
#   scripts/load-tle.sh [group]          # default group: active (~15k objects)
#   FORCE=1 scripts/load-tle.sh          # download even if the catalogue is already loaded
#   TLE_FILE=active.tle scripts/load-tle.sh   # load a file you already have; no download
#
# CelesTrak refuses (HTTP 403) repeat downloads of the same group within about two hours, so
# by default this does nothing when orbit-api already has data.
set -euo pipefail
GROUP="${1:-active}"
NS="${NAMESPACE:-dispatch}"
PORT="${PORT:-18080}"
tmp="$(mktemp -d)"
trap 'kill "${pf:-}" 2>/dev/null || true; rm -rf "$tmp"' EXIT

kubectl -n "$NS" port-forward svc/orbit-api "$PORT:8080" >/dev/null 2>&1 &
pf=$!
for _ in $(seq 30); do curl -fs "localhost:$PORT/actuator/health" >/dev/null && break; sleep 1; done

if [ -z "${TLE_FILE:-}" ] && [ "${FORCE:-0}" != 1 ]; then
  first="$(curl -fsS "localhost:$PORT/api/satellites?limit=1")"
  if [ "$first" != "[]" ]; then
    echo "orbit-api already has a catalogue; not downloading again (FORCE=1 to override)"
    exit 0
  fi
fi

if [ -n "${TLE_FILE:-}" ]; then
  cp "$TLE_FILE" "$tmp/tle.txt"
else
  echo "downloading CelesTrak group '$GROUP'..."
  code="$(curl -sSL -w '%{http_code}' -o "$tmp/tle.txt" \
    "https://celestrak.org/NORAD/elements/gp.php?GROUP=${GROUP}&FORMAT=tle")"
  if [ "$code" = 403 ]; then
    echo "CelesTrak returned 403: this group was downloaded recently. Wait ~2 hours, or pass" >&2
    echo "a saved copy with TLE_FILE=path/to/file.tle." >&2
    exit 1
  elif [ "$code" != 200 ]; then
    echo "CelesTrak returned HTTP $code" >&2
    exit 1
  fi
fi
echo "$(($(wc -l < "$tmp/tle.txt") / 3)) element sets to load"

curl -fsS -X POST -H 'Content-Type: text/plain' --data-binary "@$tmp/tle.txt" "localhost:$PORT/api/admin/tle"
echo
