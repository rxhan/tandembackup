#!/bin/bash
# Prüft das Sortieren von VM-Sicherungen mit dem echten Programm „vma“ von Proxmox:
# Inhalt bitgenau gleich, zweite Sicherung derselben VM fast ohne neue Daten.
# Aufruf: test/vma.sh <Agent-Programm für Linux amd64>
set -euo pipefail
AGENT=$(realpath "$1")
exec docker run --rm -i -v "$AGENT":/agent:ro debian:trixie-slim bash -s <<'I'
set -euo pipefail; export DEBIAN_FRONTEND=noninteractive; cd /tmp
apt-get -qq update; apt-get -qq install -y --no-install-recommends curl ca-certificates restic >/dev/null 2>&1
S=/usr/share/keyrings/proxmox.gpg; curl -fsSL -o $S https://enterprise.proxmox.com/debian/proxmox-archive-keyring-trixie.gpg
echo "136673be77aba35dcce385b28737689ad64fd785a797e57897589aed08db6e45  $S" | sha256sum -c >/dev/null
echo "deb [signed-by=$S] http://download.proxmox.com/debian/pve trixie pve-no-subscription" >/etc/apt/sources.list.d/pve.list; apt-get -qq update
apt-get -qq install -y --no-install-recommends libproxmox-backup-qemu0 librbd1 librados2 libiscsi7 liburing2 libaio1t64 libcurl3t64-gnutls libglib2.0-0t64 libnuma1 >/dev/null 2>&1
apt-get -qq download pve-qemu-kvm; dpkg-deb --fsys-tarfile pve-qemu-kvm_*.deb | tar x ./usr/bin/vma; rm pve-qemu-kvm_*.deb; vma=usr/bin/vma
(head -c 100M /dev/urandom; seq 1 12000000; head -c 40M /dev/zero) >a.raw; truncate -s 300M a.raw; head -c 5000192 /dev/urandom >b.raw; echo 'name: test' >100.conf
for x in eins zwei; do $vma create $x.vma -c 100.conf drive-scsi0=a.raw drive-scsi1=b.raw >/dev/null 2>&1; /agent vma-strom cat $x.vma >$x.neu; done
$vma verify eins.neu >/dev/null; echo "OK   Proxmox nimmt die sortierte Datei an"
$vma extract eins.neu aus >/dev/null; cmp -n 314572800 a.raw aus/*scsi0*; cmp -n 5000192 b.raw aus/*scsi1*; cmp 100.conf aus/100.conf; echo "OK   Datenträger und Konfiguration bitgenau gleich"
# Der erste Fall ist ein vollständiger Strom, bei dem nur vzdump einen Fehler meldet.
for c in 'cat eins.vma; exit 1' 'head -c 50M eins.vma'; do if /agent vma-strom sh -c "$c" >/dev/null 2>&1; then echo "FAIL Fehler nicht gemeldet: $c"; exit 1; fi; done; echo "OK   Abbruch von vzdump und unvollständiger Strom gemeldet"
export RESTIC_PASSWORD=x
neu() { restic -q init -r r; for f in "$@"; do restic -r r backup --json --stdin --stdin-filename v <$f | sed -n 's/.*"data_added_packed":\([0-9]*\).*/\1/p' | tail -1; done | tail -1; rm -rf r; }
A=$(neu eins.vma zwei.vma); B=$(neu eins.neu zwei.neu); echo "     neu bei der zweiten Sicherung: bisher $A Byte, sortiert $B Byte"
[ "$B" -lt 15000000 ]; echo "OK   zweite Sicherung braucht kaum Platz"
I
