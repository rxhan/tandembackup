#!/usr/bin/env bash
# Baut die Images einer früheren Version für die Gruppe "update". Ohne Angabe: letztes Release.
set -euo pipefail
cd "$(dirname "$0")/../.."
REF=${1:-$(git describe --tags --abbrev=0 --match 'v*' HEAD^)}
O=$(mktemp -d); trap 'rm -rf "$O"' EXIT; git archive "$REF" | tar x -C "$O"
# Vor dem ersten Release hieß das Projekt anders. Stände von damals bekommen die heutigen Namen. Entfällt mit v0.1.0.
if grep -q '^module bruder' "$O/go.mod"; then
  grep -rlIiE 'bruder|brüder|BB_|bb[0-]|/bb' "$O" | xargs sed -i -E 's/BruderBackup/TandemBackup/g; s/bruderbackup/tandembackup/g; s/\bBB_/TB_/g; s/\bbb0\b/tb0/g; s/X-BB-/X-TB-/g; s#/run/bb#/run/tb#g; s/Brüder/Partner/g; s/Bruder/Partner/g; s/bruder/partner/g'
fi
for t in netz node; do docker build -q --target $t --build-arg VERSION="alt-$REF" -t tandembackup-$t:alt "$O" >/dev/null; done
echo "Frühere Version: $REF"
