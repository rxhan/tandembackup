#!/usr/bin/env bash
# Update des Agents unter Linux mit echtem systemd und dem echten, signierten Release 0.1.0-beta.1.
# Aufruf: [AUTO=1] test/agent-update.sh <Ordner mit älteren Paketen (VERSION=dev)>. Braucht einen Container mit SYS_ADMIN, nur für systemd.
set -euo pipefail
cd "$(dirname "$0")/.."; O=$(realpath "$1"); T=$(mktemp -d); N=tbupdate$$
trap 'docker rm -f $N >/dev/null 2>&1; rm -rf "$T"' EXIT
test/release-holen.sh "$T"
docker build -q -t tandembackup-systemd:dev - >/dev/null <<'D'
FROM debian:13-slim
RUN apt-get update && apt-get install -y --no-install-recommends systemd systemd-sysv python3 openssl ca-certificates && rm -rf /var/lib/apt/lists/*
RUN openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj /CN=node.example.com -addext subjectAltName=DNS:node.example.com -keyout /k.pem -out /usr/local/share/ca-certificates/t.crt 2>/dev/null && update-ca-certificates
ENV container=docker
# systemd braucht eine beschreibbare cgroup, Docker hängt sie nur lesbar ein.
CMD ["sh", "-c", "mount -o remount,rw /sys/fs/cgroup; exec /sbin/init"]
D
[ -z "${AUTO:-}" ] || touch "$T/auto"
docker run -d --name $N --network none --cgroupns private --cap-add SYS_ADMIN --security-opt apparmor=unconfined --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
  --add-host node.example.com:127.0.0.1 -v "$O:/p:ro" -v "$T:/r" -v "$PWD/test/fakenode.py:/fakenode.py:ro" tandembackup-systemd:dev >/dev/null
docker exec $N sh -c 'for i in $(seq 40); do systemctl is-system-running 2>/dev/null | grep -qE "running|degraded" && exit; sleep .5; done; systemctl is-system-running; exit 1' || { docker logs $N | tail; echo "FAIL systemd startet nicht"; exit 1; }
docker exec -i $N sh -c 'cat >/t.sh; sh /t.sh' <<'E2'
A=tandembackup-agent; f=0
p() { t=$1; shift; if "$@" >/tmp/o 2>&1; then echo "OK   $t"; else echo "FAIL $t"; tail -n 6 /tmp/o; f=1; fi; }
warte() { for i in $(seq 60); do "$@" >/dev/null 2>&1 && return; sleep .5; done; "$@"; }
sagt() { m=$1; shift; "$@" 2>&1 | tee /dev/stderr | grep -q "$m"; }
nein() { ! "$@"; }
mkdir -p /etc/systemd/system/$A.service.d; printf '[Service]\nEnvironment=TB_AGENT_TAKT=2s\n' >/etc/systemd/system/$A.service.d/t.conf
dpkg -i /p/tandembackup-agent_*_amd64.deb >/dev/null; warte $A zustand; ALT=$($A version)
systemd-run -q --unit=fakenode python3 /fakenode.py /r /usr/local/share/ca-certificates/t.crt /k.pem 0.1.0-beta.1
p "vor dem Koppeln kein Update" nein $A api POST /api/update
warte sh -c "$A koppeln node.example.com:8443 AAAAA-AAAAA"
kennung() { grep -o '"sign_key[^,]*' /var/lib/$A/agent.json; }; K=$(kennung)
p "Agent zeigt die neue Version an" warte sagt "Verfügbar: 0.1.0-beta.1" $A update --pruefen
D=/r/tandembackup-agent_amd64.deb; cp $D /tmp/echt
printf x >>$D; p "manipuliertes Paket abgelehnt" sagt "Herkunftsnachweis ungültig" $A update
cp /r/tandembackup-agent-setup.exe $D; p "echtes, aber falsches Paket abgelehnt" sagt "nicht für dieses Gerät" $A update
cp /tmp/echt $D; mv /r/tandembackup-agent.sigstore.json /tmp/n; p "ohne Nachweis abgelehnt" sagt "Herkunftsnachweis" $A update; mv /tmp/n /r/tandembackup-agent.sigstore.json
p "nichts installiert, nichts liegen geblieben" [ "$($A version)" = "$ALT" -a ! -e /var/lib/$A/update ]
p "ohne Automatik bleibt die alte Version" sh -c "sleep 5; [ \"\$($A version)\" = '$ALT' ]"
if [ -e /r/auto ]; then
  $A update-automatisch an; sed -i 's/"update_versuch": [0-9]*/"update_versuch": 0/' /var/lib/$A/agent.json; systemctl restart $A
  p "Automatik installiert von selbst" warte sh -c "[ \"\$($A version)\" = 0.1.0-beta.1 ]"
else
  p "echtes Paket installiert" sagt "Fertig. Installiert: 0.1.0-beta.1" $A update
fi
p "Dienst läuft in der neuen Version" warte sagt "TandemBackup 0.1.0-beta.1" $A zustand
p "Zustand unverändert" [ -n "$K" -a "$K" = "$(kennung)" ]
p "Paketverwaltung in Ordnung" sh -c "dpkg --audit | wc -c | grep -qx 0 && dpkg -s $A | grep -q '^Status: install ok installed'"
[ $f = 0 ] || { journalctl --no-pager -u $A -u tandembackup-update | tail -25; }
exit $f
E2
