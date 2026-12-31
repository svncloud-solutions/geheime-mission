#!/usr/bin/env bash
# Installiert das Chart in einem vorhandenen kind-Cluster, erzwingt dort den Pod-Sicherheits-
# standard „restricted“ und spielt eine Runde über port-forward, mit neuem Pod mittendrin.
# Aufruf: deploy/kind-test.sh <image:tag> [Clustername]
set -euo pipefail
cd "$(dirname "$0")/.."
image=${1:?image:tag fehlt}
cluster=${2:-kind}
ns=geheime-mission-test
port=18097
k() { kubectl --context "kind-$cluster" -n "$ns" "$@"; }

kind load docker-image "$image" --name "$cluster"
k create namespace "$ns" --dry-run=client -o yaml | k apply -f -
k label --overwrite namespace "$ns" pod-security.kubernetes.io/enforce=restricted pod-security.kubernetes.io/warn=restricted
helm upgrade --install party deploy/helm/geheime-mission --kube-context "kind-$cluster" -n "$ns" \
  -f deploy/examples/missionen.yaml --set publicURL="http://localhost:$port" \
  --set image.repository="${image%:*}" --set image.tag="${image##*:}" --set image.pullPolicy=Never \
  --set persistence.enabled=true --set networkPolicy.enabled=true --wait --timeout 120s

forward() {
  # direkt statt über k(), damit $! der Prozess selbst ist
  kubectl --context "kind-$cluster" -n "$ns" port-forward service/party-geheime-mission "$port:80" > /dev/null &
  forward_pid=$!
  for _ in $(seq 50); do curl -sf "http://localhost:$port/readyz" > /dev/null && return; sleep 0.2; done
  echo "port-forward kommt nicht hoch" >&2; exit 1
}
trap 'kill "${forward_pid:-}" 2>/dev/null || true' EXIT

state=$(mktemp -d)
forward
(cd e2e && BASE_URL="http://localhost:$port" STATE="$state" npx playwright test --config cluster.config.js --trace off -g 'erste Hälfte')
kill "$forward_pid"
k delete pod -l app.kubernetes.io/instance=party --wait
k rollout status deployment/party-geheime-mission --timeout 90s
forward
(cd e2e && BASE_URL="http://localhost:$port" STATE="$state" npx playwright test --config cluster.config.js --trace off -g 'zweite Hälfte')
restarts=$(k get pods -l app.kubernetes.io/instance=party -o jsonpath='{.items[*].status.containerStatuses[*].restartCount}')
[ "$restarts" = 0 ] || { echo "Container wurde $restarts mal neu gestartet" >&2; exit 1; }
echo "Runde im Cluster in Ordnung"
