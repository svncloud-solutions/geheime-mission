#!/usr/bin/env bash
# Prüft das Chart: lint, alle Varianten rendern, gegen die Kubernetes-Schemas halten.
# Braucht helm, kubeconform und python3.
set -euo pipefail
cd "$(dirname "$0")/.."
chart=deploy/helm/geheime-mission
schemas=(-schema-location default -schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json')
tmp=$(mktemp -d)

fail() { echo "FEHLER: $*" >&2; exit 1; }

for access in httproute ingress; do
  helm lint --strict "$chart" -f "$chart/ci/$access-values.yaml"
  for persistence in false true; do
    for missions in none example; do
      args=(-f "$chart/ci/$access-values.yaml" --set "persistence.enabled=$persistence")
      [ "$missions" = example ] && args+=(-f deploy/examples/missionen.yaml)
      helm template party "$chart" --kube-version 1.38.0 "${args[@]}" > "$tmp/$access-$persistence-$missions.yaml"
    done
  done
done
for v in 1.36.0 1.37.0 1.38.0; do
  kubeconform -strict -summary -kubernetes-version "$v" "${schemas[@]}" "$tmp"/*.yaml
done

# Ohne publicURL und bei Tippfehlern bricht das Chart mit einer verständlichen Meldung ab.
expect_error() {
  local want=$1; shift
  local out
  if out=$(helm template party "$chart" --kube-version 1.38.0 "$@" 2>&1); then fail "$* müsste scheitern"; fi
  grep -q "$want" <<<"$out" || fail "$*: „$want“ fehlt in: $out"
}
expect_error 'publicURL fehlt'
expect_error 'additional properties' --set publicURL=https://mission.example.org --set replicas=2
expect_error 'missions' --set publicURL=https://mission.example.org --set 'missions.saetze[0].txt=x'
expect_error 'nicht beides' --set publicURL=https://mission.example.org -f deploy/examples/missionen.yaml --set missions.existingConfigMap=x
expect_error 'hostnames' --set publicURL=https://mission.example.org --set httpRoute.enabled=true --set 'httpRoute.parentRefs[0].name=g'

# Offene Spiele stehen nur auf der Startseite, wenn es ausdrücklich gewählt ist.
grep -A1 'name: LIST_GAMES' "$tmp/httproute-false-none.yaml" | grep -q '"false"' || fail 'listGames ist nicht aus'
grep -A1 'name: LIST_GAMES' "$tmp/ingress-false-none.yaml" | grep -q '"true"' || fail 'listGames wirkt nicht'

# Die Vorlage und die eingebaute Beispielliste sind dieselben Missionen.
python3 - "$tmp/httproute-false-example.yaml" internal/missions/beispiel.json <<'PY'
import json, re, sys
text = open(sys.argv[1], encoding='utf-8').read()
body = re.search(r'missionen\.json: \|\n((?:    .*\n)+)', text).group(1)
if json.loads(body) != json.load(open(sys.argv[2], encoding='utf-8')):
    sys.exit('deploy/examples/missionen.yaml und internal/missions/beispiel.json unterscheiden sich')
PY
echo "Chart in Ordnung"
