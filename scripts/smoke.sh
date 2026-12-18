#!/usr/bin/env bash
# End-to-end check against the services running in Kubernetes, via kubectl port-forward.
set -euo pipefail
NS="${NAMESPACE:-dispatch}"
API=18080 SIM=18090 GRPC=19090
pids=()
trap 'kill "${pids[@]}" 2>/dev/null || true' EXIT
kubectl -n "$NS" port-forward svc/orbit-api "$API:8080" >/dev/null 2>&1 & pids+=($!)
kubectl -n "$NS" port-forward svc/netsim "$SIM:8080" "$GRPC:9090" >/dev/null 2>&1 & pids+=($!)
for _ in $(seq 30); do
  curl -fs "localhost:$API/actuator/health" >/dev/null && curl -fs "localhost:$SIM/healthz" >/dev/null && break
  sleep 1
done

step() { printf '\n== %s\n' "$*"; }
step "orbit-api: search"
curl -fsS "localhost:$API/api/satellites?name=ISS&limit=3"; echo
step "orbit-api: ISS position now"
curl -fsS "localhost:$API/api/satellites/25544/position"; echo
step "orbit-api: ISS trajectory (first 2 of 46 points)"
curl -fsS -o /tmp/trajectory.json "localhost:$API/api/satellites/25544/trajectory?minutes=90&stepSeconds=120"
head -c 400 /tmp/trajectory.json; echo
step "orbit-api: satellites within 1000 km of Boston (count, latency)"
curl -fsS -o /tmp/nearby.json -w "HTTP %{http_code} in %{time_total}s\n" "localhost:$API/api/nearby?lat=42.36&lon=-71.06&radiusKm=1000&limit=500"
grep -o '"noradId"' /tmp/nearby.json | wc -l

step "netsim: scenarios"
ID=$(curl -fsS "localhost:$SIM/v1/scenarios" | sed -n 's/^\[{"id":"\([0-9a-f]*\)".*/\1/p')
[ -n "$ID" ] || ID=$(curl -fsS -X POST "localhost:$SIM/v1/scenarios" | sed -n 's/^{"id":"\([0-9a-f]*\)".*/\1/p')
echo "scenario $ID"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
# Set NETSIMCTL to a built netsimctl binary to skip `go run`.
ctl() {
  if [ -n "${NETSIMCTL:-}" ]; then "$NETSIMCTL" "$@"; else (cd "$ROOT/services/netsim" && go run ./cmd/netsimctl "$@"); fi
}
step "netsim: WebSocket stream (3 ticks)"
ctl ws -http "localhost:$SIM" -id "$ID" -n 3
step "netsim: gRPC stream (2 ticks) + ListLinks"
ctl grpc -grpc "localhost:$GRPC" -id "$ID" -n 2
