#!/usr/bin/env bash
# Baut die Images einer früheren Version für die Gruppe "update". Ohne Angabe: letztes Release.
set -euo pipefail
cd "$(dirname "$0")/../.."
REF=${1:-$(git describe --tags --abbrev=0 --match 'v*' HEAD^)}
O=$(mktemp -d); trap 'rm -rf "$O"' EXIT; git archive "$REF" | tar x -C "$O"
for t in netz node; do docker build -q --target $t --build-arg VERSION="alt-$REF" -t bruderbackup-$t:alt "$O" >/dev/null; done
echo "Frühere Version: $REF"
