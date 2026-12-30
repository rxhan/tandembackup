#!/bin/sh
# restic und rest-server müssen überall dieselbe Version haben.
set -eu
cd "$(dirname "$0")/.."
r=$(sed -n 's/^FROM restic\/restic:\([0-9.]*\).*/\1/p' pakete/versionen/Dockerfile); s=$(sed -n 's/^FROM restic\/rest-server:\([0-9.]*\).*/\1/p' pakete/versionen/Dockerfile)
grep -q "^ARG RESTIC=$r$" Dockerfile && grep -q "REST_VERSION=$s$" Dockerfile && grep -q "restic_${r}_linux_amd64.bz2" test/integration/Dockerfile || { echo "Versionen weichen ab: restic $r, rest-server $s"; exit 1; }
echo "restic $r, rest-server $s"
