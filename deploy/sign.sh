#!/usr/bin/env bash
# Signiert Image und Chart, hängt die SBOM an das Image und prüft das Ergebnis.
# ghcr.io führt Signatur und SBOM eines Images in einer gemeinsamen Liste, die cosign liest und
# neu schreibt. Kommt dabei ein alter Stand zurück, geht ein Eintrag verloren. Deshalb wird
# nachgesehen und das Fehlende ergänzt, bis alles da ist.
# Aufruf: deploy/sign.sh <image@digest> <chart@digest> <sbom.spdx.json>
# SIGN_ARGS und VERIFY_ARGS: zusätzliche Argumente für cosign, durch Leerzeichen getrennt.
set -euo pipefail
image=$1 chart=$2 sbom=$3
read -ra sign_args <<< "${SIGN_ARGS:-}"
read -ra verify_args <<< "${VERIFY_ARGS:-}"

# Der Typ gehört zur Prüfung: cosign 3.1.5 lässt auch eine angehängte SBOM als Signatur gelten.
signed() { cosign verify "${verify_args[@]}" "$1" 2> /dev/null | grep -F '"type":"https://sigstore.dev/cosign/sign/v1"' > /dev/null; }
attested() { cosign verify-attestation --type spdxjson "${verify_args[@]}" "$image" > /dev/null 2>&1; }

for attempt in 1 2 3 4 5; do
  signed "$image" || cosign sign --yes "${sign_args[@]}" --recursive "$image"
  attested || cosign attest --yes "${sign_args[@]}" --type spdxjson --predicate "$sbom" "$image"
  signed "$chart" || cosign sign --yes "${sign_args[@]}" "$chart"
  sleep "${WAIT:-20}"
  if attested && signed "$image" && signed "$chart"; then
    echo "Signaturen und SBOM geprüft (Durchgang $attempt)"
    exit 0
  fi
  echo "Durchgang $attempt: noch nicht vollständig" >&2
done
echo "Signaturen oder SBOM fehlen" >&2
cosign verify "${verify_args[@]}" "$image" > /dev/null || true # zeigt den Grund im Log
cosign verify "${verify_args[@]}" "$chart" > /dev/null || true
exit 1
