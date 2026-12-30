#!/usr/bin/env bash
# Prüft install.sh in einem frischen Debian 13 mit nachgebautem docker. Den echten Start testet die CI auf einer Wegwerf-Maschine.
set -euo pipefail
cd "$(dirname "$0")/.."
docker run --rm --network none --tmpfs /platte --tmpfs /fat -v "$PWD:/q:ro" debian:13-slim sh -euc '
  mkdir /n; cp /q/install.sh /q/compose.yaml /q/.env.example /n; cd /n
  cat >/usr/local/bin/docker <<"D"
#!/bin/sh
echo "$*" >>/tmp/aufrufe
case "$*" in *logs*) echo "INFO Erster Start. Öffne https://x:8443 und gib diesen Einmalcode ein: aaaa-bbbb-cccc" ;; esac
D
  cat >/usr/local/bin/ip <<"D"
#!/bin/sh
case "$*" in "-6 route"*) echo "default via fe80::1 dev eth0" ;; *addr*) cat /tmp/adr ;; *) echo "192.0.2.1 dev eth0 src 192.168.1.5 uid 0" ;; esac
D
  chmod 755 /usr/local/bin/*; mkdir -p /tmp; echo "    inet6 2001:db8::5/64 scope global dynamic mngtmpaddr" >/tmp/adr
  printf "#!/bin/sh\nexit 0\n" >/usr/local/bin/modprobe; chmod 755 /usr/local/bin/modprobe
  p() { t=$1; shift; if "$@"; then echo "OK   $t"; else echo "FAIL $t"; cat /tmp/o; exit 1; fi; }
  lauf() { ./install.sh "$@" >/tmp/o 2>&1; }
  nein() { ! "$@"; }
  p "ohne Ordner nur Hilfe" nein lauf
  p "fehlender Ordner" nein lauf /gibtsnicht; grep -q "Datenträger einhängen" /tmp/o
  mkdir /aufsystem
  p "Systemdatenträger abgelehnt" nein lauf /aufsystem; grep -q "nicht eingehängt" /tmp/o
  p "bei Fehlern nichts verändert" [ ! -e .env -a ! -e /aufsystem/tandembackup ]
  p "nur prüfen" lauf /platte --pruefen; p "nur prüfen verändert nichts" [ ! -e .env -a ! -e /platte/tandembackup ]
  echo "    inet6 2001:db8::5/64 scope global temporary dynamic" >/tmp/adr; lauf /platte --pruefen; p "Privacy-Adressen gemeldet" grep -q "Privacy Extensions" /tmp/o
  : >/tmp/adr; p "ohne IPv6 abgelehnt" nein lauf /platte
  echo "    inet6 2001:db8::5/64 scope global dynamic" >/tmp/adr
  p "Installation" lauf /platte; p "zeigt Adresse und Einmalcode" sh -c "grep -q https://192.168.1.5:8443 /tmp/o && grep -q aaaa-bbbb-cccc /tmp/o"
  p ".env geschützt und ausgefüllt" sh -c "[ \$(stat -c %a .env) = 600 ] && grep -qx TB_SPEICHER=/platte/tandembackup .env"
  p "Ordner gehört dem Node" [ "$(stat -c %u:%a /platte/tandembackup)" = 10001:700 ]
  echo TB_NAME=Eigen >>.env; lauf /platte; p "zweiter Lauf erhält .env" grep -q Eigen .env'
