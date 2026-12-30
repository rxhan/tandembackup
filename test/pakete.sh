#!/usr/bin/env bash
# Prüft die Linux-Pakete in einem frischen Debian. Aufruf: test/pakete.sh <Ordner mit den Paketen>
set -euo pipefail
O=$(realpath "$1"); (cd "$O" && sha256sum -c --quiet SHA256SUMS)
docker run --rm --network none -v "$O:/p:ro" debian:13-slim sh -euc '
  D=$(ls /p/*_amd64.deb); dpkg -i $D >/dev/null
  tandembackup-agent version; /usr/lib/tandembackup-agent/restic version
  [ "$(find $(dpkg -L tandembackup-agent) -maxdepth 0 \( ! -user root -o -perm /022 \) ! -type l 2>/dev/null | wc -l)" = 0 ]
  tandembackup-agent dienst & P=$!; sleep 2; kill -0 $P; tandembackup-agent zustand | grep -q "tandembackup-agent einrichten"
  [ "$(stat -c %a /var/lib/tandembackup-agent /var/lib/tandembackup-agent/agent.json | tr "\n" " ")" = "700 600 " ]
  dpkg -i $D >/dev/null; kill $P; dpkg --purge tandembackup-agent; [ -s /var/lib/tandembackup-agent/agent.json ]
  for a in amd64 arm64; do dpkg-deb -f /p/*_$a.deb Architecture; dpkg-deb -c /p/*_$a.deb | grep lib/systemd/system/tandembackup-agent.service >/dev/null; done
  # e_machine im ELF-Kopf: 3e = x86-64, b7 = aarch64
  for a in amd64:3e arm64:b7; do dpkg-deb -x /p/*_${a%:*}.deb /tmp/${a%:*}; for f in usr/bin/tandembackup-agent usr/lib/tandembackup-agent/restic; do [ "$(od -An -tx1 -j18 -N1 /tmp/${a%:*}/$f | tr -d " ")" = ${a#*:} ]; done; done'
echo "Linux-Pakete in Ordnung"
