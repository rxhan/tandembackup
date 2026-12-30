#!/usr/bin/env bash
# Startet alle Gruppen parallel in einem neuen Temp-Verzeichnis. Exit 1, sobald eine scheitert.
set -uo pipefail
D=$(cd "$(dirname "$0")" && pwd); T=$(mktemp -d "${TMPDIR:-/tmp}/weiterleitung.XXXXXX"); P=${1:-18100}
declare -A J; rc=0
for g in abbruch reihenfolge schutz faelschung wartung; do
  timeout 170 bash "$D/test.sh" $g "$T" "$P" >"$T/$g.log" 2>&1 & J[$g]=$!; P=$((P+10))
done
for g in "${!J[@]}"; do
  wait "${J[$g]}"; r=$?
  grep -E '^(OK|FAIL|INFO)' "$T/$g.log"
  [ $r = 0 ] || { echo "GRUPPE $g GESCHEITERT (exit $r)"; tail -5 "$T/$g.log"; rc=1; }
done
rm -rf "$T"; exit $rc
