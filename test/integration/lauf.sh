#!/usr/bin/env bash
# Integrationstest: zwei Standorte mit den echten Images.
#
#   Netz A --- Router --- Netz B      "aussen" hängt ebenfalls am Router
#
# Jeder Standort ist ein "Wirt"-Container. netz und node teilen sich dessen
# Netzwerk, so wie sie sich in Produktion das Netz des Hosts teilen.
# Am echten Host, an echter Firewall und echtem DNS wird nichts verändert.
set -uo pipefail
export LC_ALL=C
cd "$(dirname "$0")/../.."
TEIL=${1:-alle}
# Der Node hält 1 GB Reserve frei. Mit zu wenig Platz scheitern Tests aus dem falschen Grund.
frei=$(df -Pm "$(docker info -f '{{.DockerRootDir}}')" | awk 'NR==2{print $4}'); noetig=$([ "$TEIL" = alle ] && echo 2500 || echo 1700)
[ "$frei" -ge "$noetig" ] || { echo "Zu wenig Speicherplatz für die Tests: $frei MB frei, $noetig MB nötig."; exit 2; }
if [ "$TEIL" = alle ]; then # Teile laufen parallel in getrennten Netzen
  L=$(mktemp -d "${TMPDIR:-/tmp}/tblogs.XXXXXX"); rc=0; declare -A J
  # Wellen, damit zwei Kerne und 4 GB RAM reichen
  for welle in "sperre stoerung standard" "sicherung platte" "schutz wartung" "oberflaeche proxmox" "update"; do
    for t in $welle; do bash "$0" $t >"$L/$t" 2>&1 & J[$t]=$!; done
    for t in $welle; do wait "${J[$t]}" || rc=1; echo "######## $t"; cat "$L/$t"; done
  done
  rm -rf "$L"; exit $rc
fi
case $TEIL in
  sperre) G=1 ;;
  stoerung) G=2 ;;
  standard) G=3; ABSTAND=60; UEBERGANG=300 ;; # Werte wie in Produktion
  sicherung) G=4 ;;
  schutz) G=5 ;;
  wartung) G=6 ;;
  platte) G=7 ;;
  oberflaeche) G=8 ;;
  proxmox) G=9 ;;
  update) G=10; NODEBILD=tandembackup-node:alt; NETZBILD=tandembackup-netz:alt ;; # vorher test/integration/alt.sh
  *) echo "Aufruf: $0 [alle|sperre|stoerung|standard|sicherung|schutz|platte|wartung|oberflaeche|proxmox|update]"; exit 2 ;;
esac
P=tbtest$G; T=$(mktemp -d "${TMPDIR:-/tmp}/tbtest.XXXXXX"); FEHLER=0
UEBERGANG=${UEBERGANG:-8}; ABSTAND=${ABSTAND:-5}
PORT=41820; WEB=8443; STATUS=8081; 

ok()  { echo "OK   $* (${SECONDS}s)"; }
bad() { echo "FAIL $*"; FEHLER=$((FEHLER+1)); }
pruef() { local t=$1; shift; if "$@" >"$T/aus" 2>&1; then ok "$t"; else bad "$t"; sed 's/^/     | /' "$T/aus" | tail -8; fi; }
nicht() { ! "$@"; }
warte() { local s=$1 ende; ende=$(($(date +%s)+s)); shift; until "$@" >/dev/null 2>&1; do [ "$(date +%s)" -lt $ende ] || return 1; sleep .5; done; }
in_() { docker exec "$P-$1" "${@:2}"; }
aufraeumen() {
  docker ps -aq --filter "label=$P" | xargs -r docker rm -fv >/dev/null 2>&1
  docker volume ls -q --filter "label=$P" | xargs -r docker volume rm >/dev/null 2>&1
  docker network ls -q --filter "label=$P" | xargs -r docker network rm >/dev/null 2>&1
  rm -rf "$T"
}
trap aufraeumen EXIT
start() { docker run -d --label $P --name "$P-$1" "${@:2}" >/dev/null || { bad "Start $1"; exit 1; }; }

netzwerk() { docker network create --label $P --internal "$@" >/dev/null || exit 1; }
netzwerk --subnet 172.31.$((240+G)).0/24 $P-infra
netzwerk --ipv6 --subnet 172.31.$((230+G)).0/28 --subnet 2001:db8:${G}a::/64 --gateway 2001:db8:${G}a::fff $P-a
netzwerk --ipv6 --subnet 172.31.$((230+G)).16/28 --subnet 2001:db8:${G}b::/64 --gateway 2001:db8:${G}b::fff $P-b
netzwerk --ipv6 --subnet 172.31.$((230+G)).32/28 --subnet 2001:db8:${G}f::/64 --gateway 2001:db8:${G}f::fff $P-aussen

V6=(--sysctl net.ipv6.conf.all.disable_ipv6=0 --cap-add NET_ADMIN --dns 172.31.$((240+G)).2)
start fakes --network $P-infra --ip 172.31.$((240+G)).2 -e FAKE_IP=172.31.$((240+G)).2 -e PEBBLE_IP=172.31.$((240+G)).3 tandembackup-fakes:dev
start pebble --network $P-infra --ip 172.31.$((240+G)).3 -e PEBBLE_VA_NOSLEEP=1 -e PEBBLE_WFE_NONCEREJECT=0 \
  ghcr.io/letsencrypt/pebble:latest@sha256:0c81f05db371f436c97fb894bd6d2ab8fc9c8e2ce40f8bef8a8e15941bcd75ef -config test/config/pebble-config.json -dnsserver 172.31.$((240+G)).2:53
start router "${V6[@]}" --network $P-aussen --ip6 2001:db8:${G}f::1 --sysctl net.ipv6.conf.all.forwarding=1 tandembackup-werkzeug:dev
docker network connect --ip6 2001:db8:${G}a::1 $P-a $P-router; docker network connect --ip6 2001:db8:${G}b::1 $P-b $P-router
start aussen "${V6[@]}" --network $P-aussen --ip6 2001:db8:${G}f::66 tandembackup-werkzeug:dev
start geraet "${V6[@]}" --network $P-a --ip6 2001:db8:${G}a::20 -e TB_AGENT_TAKT=2s -e SSL_CERT_FILE=/ca.pem tandembackup-geraet:dev
start wirt-a "${V6[@]}" --network $P-a --ip6 2001:db8:${G}a::10 --sysctl net.ipv6.conf.all.forwarding=1 tandembackup-werkzeug:dev
start wirt-b "${V6[@]}" --network $P-b --ip6 2001:db8:${G}b::10 --sysctl net.ipv6.conf.all.forwarding=1 tandembackup-werkzeug:dev
for s in a b; do docker network connect $P-infra $P-wirt-$s; done
iface() { in_ "$1" ip -o -6 addr | awk -v p="$2" 'index($4,p)==1{print $2; exit}'; }
standardweg() { in_ "$1" ip -6 route replace default via "$2"; }
standardweg wirt-a 2001:db8:${G}a::1; standardweg geraet 2001:db8:${G}a::1
standardweg wirt-b 2001:db8:${G}b::1; standardweg aussen 2001:db8:${G}f::1
IFA=$(iface wirt-a 2001:db8:${G}a::10); IFB=$(iface wirt-b 2001:db8:${G}b::10)
warte 10 docker cp $P-fakes:/tmp/ca.pem "$T/ca1.pem"; docker cp $P-pebble:/test/certs/pebble.minica.pem "$T/ca2.pem" >/dev/null 2>&1
cat "$T/ca1.pem" "$T/ca2.pem" >"$T/ca.pem"; chmod 755 "$T"; chmod 644 "$T/ca.pem"
fake() { in_ router true; docker exec $P-werk curl -sf "http://172.31.$((240+G)).2:8000/$1"; }
start werk --network $P-infra tandembackup-werkzeug:dev

HART=(--read-only --cap-drop ALL --security-opt no-new-privileges:true)
for s in a b; do for v in state config sock daten; do docker volume create --label $P $P-$v-$s >/dev/null; done; done
netz() { # standort iface
  start netz-$1 "${HART[@]}" --cap-add NET_ADMIN --network container:$P-wirt-$1 -v $P-state-$1:/state -v $P-sock-$1:/run/tb -e TB_LAN_IF=$2 ${NETZBILD:-tandembackup-netz:dev}
}
DATEN_a=(-v $P-daten-a:/daten); DATEN_b=(-v $P-daten-b:/daten)
node() { # standort iface domain
  local -n daten=DATEN_$1
  local dyn=(); [ "${NODEBILD:-}" != tandembackup-node:alt ] || dyn=(-e "TB_DYNDNS_URL=https://ipv4.api.hosting.ionos.com/dns/v1/dyndns?q=token-$1")
  start node-$1 "${HART[@]}" --tmpfs /tmp:mode=1777 --network container:$P-wirt-$1 -v $P-config-$1:/config -v $P-sock-$1:/run/tb "${daten[@]}" \
    -v "$T/ca.pem:/ca.pem:ro" -e SSL_CERT_FILE=/ca.pem -e CURL_CA_BUNDLE=/ca.pem \
    -e TB_LAN_IF=$2 -e TB_NAME=Haus-$1 -e TB_DOMAIN=$3 -e TB_HOSTNAME=node.$3 -e TB_WG_PORT=$PORT \
    -e TB_DNS_ABSTAND=$ABSTAND -e TB_ALTE_ADRESSE=$UEBERGANG "${dyn[@]}" \
    -e TB_IONOS_PREFIX=prefix-$1 -e TB_IONOS_SECRET=secret-$1 \
    -e TB_ACME_SERVER=https://pebble:14000/dir -e TB_ACME_DNS_WARTEN=1 ${NODEBILD:-tandembackup-node:dev}
}
api() { in_ node-$1 node api "${@:2}"; } # standort methode pfad [json]
feld() { docker exec -i $P-geraet jq -r "$1"; }
netz a "$IFA"; netz b "$IFB"; node b "$IFB" example.org
if [ $TEIL = oberflaeche ]; then # A beginnt leer, wie frisch installiert
  start node-a "${HART[@]}" --tmpfs /tmp:mode=1777 --network container:$P-wirt-a -v $P-config-a:/config -v $P-sock-a:/run/tb -v $P-daten-a:/daten \
    -v "$T/ca.pem:/ca.pem:ro" -e SSL_CERT_FILE=/ca.pem -e CURL_CA_BUNDLE=/ca.pem -e TB_LAN_IF=$IFA -e TB_DNS_ABSTAND=$ABSTAND \
    -e TB_ACME_SERVER=https://pebble:14000/dir -e TB_ACME_DNS_WARTEN=1 tandembackup-node:dev
  . test/integration/oberflaeche.sh; exit $((FEHLER>0))
fi
node a "$IFA" example.com

echo "== Einrichtung und Kopplung"
pruef "beide Nodes starten ohne Tunnel-Angaben" sh -c "for s in a b; do i=0; until docker exec $P-node-\$s node api GET /api/einstellungen >/dev/null 2>&1; do i=\$((i+1)); [ \$i -lt 60 ] || exit 1; sleep .5; done; done"
for s in a b; do api $s POST /api/speicher >/dev/null || bad "Speicher $s"; done
koppeln() {
  local ein ant ca cb
  ein=$(api a POST /api/partner/einladung) && ant=$(api b POST /api/partner/annehmen "$ein") && api a POST /api/partner/abschliessen "$ant" || return 1
  ca=$(api a GET /api/status | feld .partner.code); cb=$(api b GET /api/status | feld .partner.code)
  echo "Prüfcodes: $ca $cb"; [ -n "$ca" ] && [ "$ca" = "$cb" ]
}
pruef "Kopplung über Einladung und Antwort, beide zeigen denselben Prüfcode" koppeln
KA=$(in_ netz-a netz schluessel); PSK=$(in_ netz-a cat /state/psk)
TA=$(api a GET /api/einstellungen | feld .werte.tunnel); TB=$(api a GET /api/einstellungen | feld .werte.peer_tunnel)

status_ab() { in_ wirt-a curl -sf -m 2 "http://[$TB]:$STATUS/v1/status"; }
status_ba() { in_ wirt-b curl -sf -m 2 "http://[$TA]:$STATUS/v1/status"; }
beide() { status_ab && status_ba; }
wert() { in_ netz-a nft list counter inet tandembackup "$1" | awk '/packets/{print $2}'; }
gestiegen() { local v; v=$(wert "$1"); shift; "$@" >/dev/null 2>&1; sleep .3; [ "$(wert "$Z")" -gt "$v" ]; }
sende() { in_ "$1" sh -c "for i in 1 2 3; do echo x | socat -u - 'UDP6-SENDTO:[$2]:$PORT'; done"; }

echo "== Verbindungsaufbau"
docker cp "$T/ca.pem" $P-geraet:/ca.pem >/dev/null 2>&1
pruef "Tunnel steht, beide Adressen kamen über IONOS-API und DNS" warte $((ABSTAND+60)) beide
fake liste >"$T/liste"
pruef "IONOS-API hat beide AAAA-Einträge gesetzt" sh -c "grep -q 'node.example.com AAAA 2001:db8:${G}a::10' $T/liste && grep -q 'node.example.org AAAA 2001:db8:${G}b::10' $T/liste"
pruef "große Antwort kommt durch den Tunnel (MTU)" sh -c "[ \$(docker exec $P-wirt-a curl -sf -m 5 'http://[$TB]:$STATUS/v1/probe' | wc -c) = 32768 ]"

if [ $TEIL = sperre ]; then
echo "== Zertifikat"
aussteller() { in_ node-$1 sh -c "echo | openssl s_client -connect 127.0.0.1:$WEB -servername node.$2 2>/dev/null | openssl x509 -noout -issuer -ext subjectAltName" >"$T/z-$1"; grep -q Pebble "$T/z-$1" && grep -qF "*.$2" "$T/z-$1"; }
pruef "Wildcard-Zertifikat A über acme.sh und IONOS-Nachbau" warte 60 aussteller a example.com
pruef "Wildcard-Zertifikat B über acme.sh und IONOS-Nachbau" warte 60 aussteller b example.org
api a PATCH /api/einstellungen '{"web_hostname":"web.innen.example.com"}' >/dev/null
webname() { in_ node-a sh -c "echo | openssl s_client -connect 127.0.0.1:$WEB -servername web.innen.example.com 2>/dev/null | openssl x509 -noout -ext subjectAltName" >"$T/z-w"; grep -qF 'DNS:web.innen.example.com' "$T/z-w" && grep -qF 'DNS:*.example.com' "$T/z-w"; }
pruef "eigene Adresse der Weboberfläche kommt ins Zertifikat" warte 60 webname
webcode() { in_ node-a curl -sk -o /dev/null -w '%{http_code}' -H "Host: $1:$WEB" https://127.0.0.1:$WEB/ | grep -q "$2"; }
pruef "Oberfläche unter eigener Adresse" webcode web.innen.example.com 200
pruef "Oberfläche weiter unter dem Namen des Nodes" webcode node.example.com 200
pruef "Oberfläche unter fremdem Namen gesperrt" webcode boese.example.net 421
pruef "TXT-Einträge wieder entfernt" nicht grep -q TXT <(fake liste)
fi

if [ $TEIL = sperre ]; then
echo "== Sperre"
Z=fremd_wg
pruef "Pakete von fremder Adresse an den WireGuard-Port werden verworfen" gestiegen $Z sende aussen 2001:db8:${G}a::10
v=$(wert $Z); sende wirt-b 2001:db8:${G}a::10; sleep .3
pruef "Pakete vom Partner werden nicht verworfen" [ "$(wert $Z)" = "$v" ]
# Stärkster Fall: Angreifer besitzt den Schlüssel des Partners, sitzt aber an fremder Adresse.
docker run --rm --label $P -v $P-state-b:/s:ro tandembackup-werkzeug:dev cat /s/private.key | docker exec -i $P-aussen sh -c 'umask 077; cat >/tmp/k'
echo "$PSK" | docker exec -i $P-aussen sh -c 'umask 077; cat >/tmp/p'
dieb() { in_ aussen sh -c "ip link add wgx type wireguard; wg set wgx private-key /tmp/k peer '$KA' preshared-key /tmp/p endpoint '[2001:db8:${G}a::10]:$PORT' allowed-ips ::/0 persistent-keepalive 1; ip link set wgx up"; sleep 7; in_ aussen wg show wgx latest-handshakes | awk '{exit $2!=0}'; }
pruef "gestohlener Schlüssel des Partners nützt von fremder Adresse nichts" dieb
pruef "Tunnel des echten Partners steht weiter" warte 10 beide
fi

if [ $TEIL = sperre ]; then
echo "== Erreichbarkeit"
in_ aussen nmap -6 -Pn -n -T4 --min-rate 3000 --max-retries 1 -p- -oG - 2001:db8:${G}a::10 >"$T/scan" 2>&1
pruef "Portscan von außen (alle 65535 TCP-Ports): keiner offen" sh -c "grep -q 'Status: Up' $T/scan && ! grep -q '/open/' $T/scan"
pruef "Gegenprobe: Weboberfläche ist im Heimnetz erreichbar" in_ geraet curl -skf -m 3 "https://[2001:db8:${G}a::10]:$WEB/healthz"
in_ wirt-b nmap -6 -Pn -n -T4 --min-rate 3000 --max-retries 1 -p- -oG - $TA >"$T/scan2" 2>&1
pruef "Portscan durch den Tunnel: nur die Status-API offen" sh -c "[ \"\$(grep -o '[0-9]*/open/' $T/scan2)\" = '$STATUS/open/' ]"
# Böswilliger Partner hebt seine eigenen AllowedIPs auf und zielt ins Heimnetz von A.
in_ geraet ip -6 route add $TB via 2001:db8:${G}a::10
in_ netz-b wg set tb0 peer "$KA" allowed-ips ::/0; in_ wirt-b ip -6 route add 2001:db8:${G}a::20/128 dev tb0 src $TB
in_ geraet sh -c 'socat TCP6-LISTEN:7777,fork,reuseaddr SYSTEM:"echo da"' >/dev/null 2>&1 &
sleep .5; Z=fremd_weiter
pruef "Heimnetz ist durch den Tunnel nicht erreichbar" sh -c "! docker exec $P-wirt-b curl -s -m 3 'http://[2001:db8:${G}a::20]:7777'"
pruef "… weil die Sperre es verwirft" sh -c "[ $(wert $Z) -gt 0 ]"
in_ netz-b wg set tb0 peer "$KA" allowed-ips $TA/128; in_ wirt-b ip -6 route del 2001:db8:${G}a::20/128 dev tb0
hafen() { [ "$(docker inspect -f '{{len .HostConfig.PortBindings}}' $P-netz-a $P-node-a | sort -u)" = 0 ] && nicht grep -qE '^ *ports:' compose.yaml; }
pruef "keine veröffentlichten Docker-Ports" hafen
fi

if [ $TEIL = stoerung ]; then
echo "== DNS-Störungen"
setze() { fake "setze?name=node.example.org&$1"; }
bleibt() { sleep $((ABSTAND+2)); in_ netz-a nft list set inet tandembackup gegenstelle | tee "$T/set" | grep -q "2001:db8:${G}b::10" && ! grep -q "2001:db8:${G}f::" "$T/set" && warte 5 beide; } # curl hat nur 2 s, das reicht unter Last nicht immer
docker stop -t 1 $P-node-b >/dev/null # sonst repariert B seinen Eintrag sofort selbst
nur_wg() { sleep $((ABSTAND+2)); in_ netz-a nft list set inet tandembackup gegenstelle >"$T/set"; [ "$(grep -o '2001:[0-9a-f:]*' "$T/set")" = 2001:db8:${G}b::10 ]; }
setze "aaaa=2001:db8:${G}f::66&aaaa=2001:db8:${G}f::67" >/dev/null; pruef "mehrere Einträge: abgelehnt, alte Adresse bleibt" nur_wg
setze "aaaa=fd00::66" >/dev/null;                            pruef "keine globale Adresse: abgelehnt, alte Adresse bleibt" nur_wg
setze "aaaa=" >/dev/null;                                    pruef "leere Antwort: alte Adresse bleibt" nur_wg
docker start $P-node-b >/dev/null; warte 20 beide
docker pause $P-fakes >/dev/null
pruef "DNS-Ausfall: Tunnel und Sperre bleiben" bleibt
Z=fremd_wg; pruef "DNS-Ausfall: fremde Pakete weiter verworfen" gestiegen $Z sende aussen 2001:db8:${G}a::10
docker restart -t 2 $P-netz-a >/dev/null
pruef "Neustart von netz bei DNS-Ausfall: letzte Adresse bekannt, Tunnel steht wieder" warte 40 beide
docker unpause $P-fakes >/dev/null
fi

if [ $TEIL = stoerung ] || [ $TEIL = standard ]; then
echo "== Adresswechsel an beiden Standorten zugleich"
wechsel() { # standort iface
  in_ router sh -c "ip -6 addr add 2001:db8:${G}${1}1::1/64 dev \$(ip -o -6 addr | awk '/2001:db8:${G}$1::1\//{print \$2}')"
  in_ wirt-$1 sh -c "ip -6 addr add 2001:db8:${G}${1}1::10/64 dev $2 nodad && ip -6 addr del 2001:db8:${G}$1::10/64 dev $2 && ip -6 route replace default via 2001:db8:${G}${1}1::1"
}
wechsel a "$IFA"; wechsel b "$IFB"; t0=$(date +%s)
neu() { fake liste | grep -q "2001:db8:${G}a1::10" && fake liste | grep -q "2001:db8:${G}b1::10" && beide; }
pruef "Tunnel steht nach Wechsel beider Adressen von selbst wieder" warte 300 neu
echo "     Dauer: $(($(date +%s)-t0)) s bei DNS-Abstand ${ABSTAND} s"
if [ $TEIL = stoerung ]; then
sleep "$UEBERGANG"
pruef "alte Adresse ist nach der Übergangszeit gesperrt" sh -c "docker exec $P-netz-a nft list set inet tandembackup gegenstelle | grep -q '2001:db8:${G}b1::10' && ! docker exec $P-netz-a nft list set inet tandembackup gegenstelle | grep -q '2001:db8:${G}b::10'"
fi
fi

case $TEIL in sicherung|schutz|wartung|platte|proxmox|update) . test/integration/kern.sh ;; esac

echo "== Diagnose, Rechte, Geheimnisse"
for c in netz node; do echo "     Speicherspitze $c: $(($(in_ $c-a cat /sys/fs/cgroup/memory.peak)/1048576)) MB (mit Dateicache), Programme jetzt: $(in_ $c-a sh -c "cat /proc/[0-9]*/status 2>/dev/null" | awk '/^RssAnon/{s+=$2} END{print int(s/1024)}') MB"; done
in_ node-a node diagnose >"$T/diag" 2>&1; sed 's/^/     /' "$T/diag"
pruef "Diagnose ohne Fehler, Portfreigabe als nicht prüfbar" sh -c "! grep '^\[FEHLER' $T/diag && grep -q 'NOCH NICHT PRÜFBAR\] Portfreigabe' $T/diag"
in_ netz-a nft delete table inet tandembackup
pruef "gelöschte Firewall-Tabelle wird wiederhergestellt" warte 15 in_ netz-a nft list chain inet tandembackup wireguard
pruef "node läuft ohne Root und ohne Capabilities" sh -c "docker exec $P-node-a sh -c 'id -u; grep CapEff /proc/1/status' | tr -d '\n' | grep -qE '^10001CapEff:.0+$'"
for s in a b; do docker logs $P-node-$s; docker logs $P-netz-$s; done >"$T/logs" 2>&1; cat "$T/diag" >>"$T/logs"
pruef "keine Geheimnisse in Logs und Diagnose" sh -c "[ -s $T/logs ] && ! grep -qE 'token-[ab]|secret-[ab]' $T/logs && ! grep -qF '$PSK' $T/logs"
[ $FEHLER = 0 ] || { echo "--- Logs"; tail -25 "$T/logs"; [ -z "${ACME_LOG:-}" ] || in_ node-a tail -20 /config/tls/acme-ausgabe.txt; }
echo; [ $FEHLER = 0 ] && echo "Alle Prüfungen bestanden." || { echo "$FEHLER Prüfung(en) gescheitert."; exit 1; }
