# Wird von lauf.sh eingebunden: Sicherung, Weiterleitung, Wartung, Wiederherstellung.
warte 60 sh -c "docker exec $P-node-a sh -c 'echo | openssl s_client -connect 127.0.0.1:$WEB -servername node.example.com 2>/dev/null | openssl x509 -noout -issuer' | grep -q Pebble" || bad "kein Zertifikat"
docker exec $P-werk curl -skf https://172.31.$((240+G)).3:15000/roots/0 >>"$T/ca.pem" || bad "Test-CA"
docker cp "$T/ca.pem" $P-geraet:/ca.pem >/dev/null 2>&1
IP4=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$P-a\").IPAddress}}" $P-wirt-a)

g() { docker exec "$P-$1" tandembackup-agent "${@:2}"; }        # Agent auf Gerät
zst() { g "$1" zustand --json | feld "$2"; }
status() { api "$1" GET /api/status | feld "$2"; }
geraet() { # name: weiteres Gerät im Heimnetz A
  start $1 "${V6[@]}" --network $P-a -e TB_AGENT_TAKT=2s -e SSL_CERT_FILE=/ca.pem tandembackup-geraet:dev; docker cp "$T/ca.pem" $P-$1:/ca.pem >/dev/null 2>&1
}
dienst() { docker exec -d $P-$1 sh -c 'tandembackup-agent dienst >>/tmp/agent.log 2>&1'; warte 10 g $1 zustand; }
anmelden() { # gerät name [eigenes]
  local c; c=$(api a POST /api/geraete/code "{\"eigenes_repo\":${3:-false}}" | feld .code); g $1 koppeln --ip "$IP4" --name "$2" node.example.com "$c"
}
ruhe() { [ "$(zst $1 .lauf.aktiv)" = false ]; }
bericht() { api a GET /api/berichte | feld "[.[] | select(.art==\"$1\")] | sort_by(.id) | last | \"\\(.id) \\(.ok) \\(.code)\""; }
lauf_auf() { # gerät art: Aufgabe starten und Ergebnis abwarten
  local vor; vor=$(bericht $2 | cut -d' ' -f1); g $1 api POST /api/jetzt/$2 >/dev/null || return 1
  warte 90 sh -c "[ \"\$(docker exec $P-node-a node api GET /api/berichte | docker exec -i $P-geraet jq -r '[.[]|select(.art==\"$2\")]|sort_by(.id)|last|.id')\" != '$vor' ]" || return 1
  warte 20 ruhe $1; bericht $2; [ "$(bericht $2 | cut -d' ' -f2-)" = "${3:-1 }" ]
}
# Ein neuer Plan läuft von selbst sofort. Darauf warten, sonst käme eine Sicherung von Hand zufällig doppelt.
gelaufen() { [ "$(zst "$1" ".letzte[\"$2\"] // 0")" != 0 ]; }
erste() { warte 90 gelaufen "$1" "$2" && warte 20 ruhe "$1" && [ "$(bericht sicherung | cut -d' ' -f2-)" = "1 " ]; }
synchron() { [ "$(status a '[.repos[].rueckstand]|add')" = 0 ] && [ "$(status a '[.geraete[]|select(.gesichert>0)|.gesichert==.beim_partner]|all')" = true ]; }
probe() { docker exec $P-$1 sh -c "mkdir -p /quelle/GEHEIMORDNER; head -c $2 /dev/urandom >/quelle/GEHEIMORDNER/gross; for i in 1 2 3 4 5 6 7 8 9; do echo \"GEHEIMINHALT \$i\" >/quelle/GEHEIMORDNER/GEHEIMDATEI-\$i.txt; done"; }
melden() { api $1 GET /api/ereignisse | grep "$2" >/dev/null; } # nicht -q: Mit pipefail zählt der Abbruch der Pipe als Fehler
summen() { docker exec $P-$1 sh -c "cd $2 && find . -type f | sort | xargs sha256sum"; }
# restic direkt auf einem Datenträger, wie ein Mensch mit angesteckter Platte
platte() { docker run --rm --label $P --network none --entrypoint restic -v $P-daten-$1:/platte:ro -v "$T:/t" -e RESTIC_PASSWORD="$PW" tandembackup-geraet:dev -r /platte/$2/$REPO --no-lock --no-cache "${@:3}"; }

echo "== Gerät einrichten"
if [ $TEIL = proxmox ]; then # Nachbau der Proxmox-Werkzeuge, bevor der Agent startet
  docker cp -q test/integration/pve/. $P-geraet:/usr/local/bin/
  in_ geraet sh -c 'mkdir -p /vm /neu /etc/pve/qemu-server; head -c 20m /dev/urandom >/vm/100; head -c 5m /dev/urandom >/vm/101; echo "memory: 2048" >/etc/pve/qemu-server/100.conf'
fi
dienst geraet; probe geraet 30m
pruef "Gerät koppelt sich mit Einmalcode" anmelden geraet Laptop
api a PATCH /api/geraete/"$(status a '.geraete[0].id')" '{"verwaltung":true}' >/dev/null
pruef "Repository und Passwort entstehen auf dem Gerät" g geraet neu
REPO=$(zst geraet .repo); g geraet plan Dokumente 20:00 /quelle
pruef "ohne Prüfcode vom Notfallblatt keine Sicherung" sh -c "! docker exec $P-geraet tandembackup-agent sichern"
g geraet notfallblatt /tmp/blatt.html
PW=$(in_ geraet grep -o 'class="p">[A-Z0-9-]*<' /tmp/blatt.html | sed 's/.*>\(.*\)</\1/' | head -1)
CODE=$(in_ geraet grep -o 'class="p">[0-9]*<' /tmp/blatt.html | sed 's/.*>\(.*\)</\1/' | tail -1)
pruef "falscher Prüfcode abgelehnt" sh -c "! docker exec $P-geraet tandembackup-agent bestaetigen 12345"
pruef "Einrichtung mit Prüfcode vom Notfallblatt abgeschlossen" g geraet bestaetigen "$CODE"
pruef "neuer Plan sichert von selbst" erste geraet Dokumente
pruef "Kopie beim Partner ist angekommen" warte 60 synchron
summen geraet /quelle >"$T/soll"
[ $FEHLER = 0 ] || { echo "Grundaufbau gescheitert"; docker exec $P-geraet cat /tmp/agent.log; docker logs $P-node-a 2>&1 | tail -n 8; docker logs $P-node-b 2>&1 | tail -n 15; docker run --rm -v $P-daten-b:/d:ro tandembackup-werkzeug:dev ls -laR /d | head -40; df -h / | tail -1; exit 1; }

if [ $TEIL = update ]; then
echo "== Update von der Vorversion (Kriterium 14)"
stand() { api a GET /api/status | feld '[.name,.geraete[0].name,.geraete[0].gesichert>0,(.repos|length),.partner.code]|tostring'; }
wechsel() { docker rm -f $P-netz-$1 $P-node-$1 >/dev/null; netz $1 "$2"; node $1 "$2" $3; warte 60 api $1 GET /api/status; }
version() { status $1 .version; }
VORHER=$(stand); echo "     vorher: $(version a)"
NODEBILD=tandembackup-node:dev NETZBILD=tandembackup-netz:dev
pruef "Node A startet mit der neuen Version" wechsel a "$IFA" example.com
pruef "Version gewechselt, Einstellungen und Geräte unverändert" sh -c "[ '$(version a)' = dev ] && [ '$(stand)' = '$VORHER' ]"
pruef "Tunnel zwischen neuer und alter Version" warte 60 beide
echo neu | docker exec -i $P-geraet sh -c 'cat >/quelle/nach-update'
pruef "Sicherung nach dem Update" lauf_auf geraet sicherung
pruef "neuer Node überträgt an die alte Version" warte 60 synchron
pruef "Node B startet mit der neuen Version" wechsel b "$IFB" example.org
pruef "Tunnel zwischen zwei neuen Nodes" warte 60 beide
echo neuer | docker exec -i $P-geraet sh -c 'cat >/quelle/nach-update2'
pruef "Sicherung mit zwei neuen Nodes" lauf_auf geraet sicherung
pruef "Übertragung mit zwei neuen Nodes" warte 60 synchron
platte b gast snapshots --json >"$T/snaps" 2>"$T/snapsfehler"; platte a eigene snapshots --json >"$T/snapsa" 2>>"$T/snapsfehler"
ids() { docker exec -i $P-geraet jq -r '.[].id' <"$1" | sort; }; ids "$T/snaps" >"$T/idb"; ids "$T/snapsa" >"$T/ida"
# Der Plan kann vor der ersten Sicherung von Hand schon gelaufen sein: mindestens drei Stände
pruef "Repository beim Partner vollständig, alte und neue Stände" sh -c "cat $T/snapsfehler; diff $T/ida $T/idb && [ \$(wc -l <$T/idb) -ge 3 ]"
pruef "Repository beim Partner besteht restic check" platte b gast check --read-data

echo "== Erstbefüllung der Kopie über eine USB-Platte"
docker stop -t 2 $P-node-b >/dev/null; docker exec $P-geraet sh -c "echo '$IP4 node.example.com' >>/etc/hosts"
api a POST /api/geraete/android '{"name":"Handy"}' >"$T/handy"
in_ geraet sh -c 'mkdir /bilder; head -c 60m /dev/urandom >/bilder/film'
handy() { docker exec -e RESTIC_PASSWORD=handy-passwort -e RESTIC_REST_USERNAME="$(feld .nutzer <"$T/handy")" -e RESTIC_REST_PASSWORD="$(feld .passwort <"$T/handy")" $P-geraet restic -r "rest:$(feld .adresse <"$T/handy")" "$@"; }
handy_sichert() { handy init && handy backup /bilder; }
pruef "erste Sicherung bei ausgeschaltetem Partner" handy_sichert
docker run --rm --label $P -v $P-daten-a:/a:ro -v $P-daten-b:/b tandembackup-werkzeug:dev sh -c "cd /a/eigene; for r in *; do [ \$r = $REPO ] || cp -a \$r /b/gast/; done"
v=$(in_ wirt-a cat /sys/class/net/tb0/statistics/tx_bytes); docker start $P-node-b >/dev/null
pruef "Partner übernimmt den kopierten Ordner" warte 90 synchron
v=$(($(in_ wirt-a cat /sys/class/net/tb0/statistics/tx_bytes)-v)); echo "     durch den Tunnel: $((v/1024)) KB statt 60 MB"
pruef "der Tunnel überträgt die Daten nicht noch einmal" [ $v -lt 3000000 ]
pruef "Kontingent zählt den kopierten Ordner mit" sh -c "[ $(status b .partner.gast_belegt) -gt 90000000 ]"
fi

[ $TEIL != umzug ] || . test/integration/umzug.sh

if [ $TEIL = proxmox ]; then
echo "== Proxmox VE mit nachgebauten Werkzeugen"
pve() { g geraet api GET /api/pve | feld '[.gaeste[]|.id+.typ]|sort|join(" ")'; }
pruef "Agent erkennt den Host und nur dessen eigene VMs" [ "$(zst geraet .system) $(pve)" = "proxmox 100qemu 101lxc 102qemu" ]
plan() { g geraet api PUT /api/plaene "[{\"name\":\"VMs\",\"art\":\"proxmox\",\"zeit\":\"02:00\",\"aktiv\":true,\"gaeste\":$1}]" >/dev/null; }
snaps() { g geraet api GET "/api/snapshots?quelle=$1" | feld "[.[]|select(.paths[0]|test(\"$2\"))]|sort_by(.time)|${3:-length}"; }
plan '["100","101"]'
pruef "VM und Container gesichert" erste geraet VMs
pruef "ohne Zwischenspeicher als Datenstrom, je ein Snapshot" [ "$(snaps r vzdump-qemu-100.vma) $(snaps r vzdump-lxc-101.tar)" = "1 1" ]
HOST=$(g geraet api GET '/api/snapshots?quelle=r' | feld '[.[]|select(.paths|index("/etc/pve"))]|last|.id')
pruef "Host-Konfiguration mitgesichert" sh -c "docker exec $P-node-a true; [ -n '$HOST' ] && [ '$HOST' != null ]"
pruef "Kopien beim Partner" warte 60 synchron
plan '["100","102"]'
pruef "eine VM scheitert: Bericht nennt den Fehler" lauf_auf geraet sicherung "0 vm"
pruef "die andere VM wurde trotzdem gesichert, von der gescheiterten bleibt kein halber Stand" [ "$(snaps r vzdump-qemu-100.vma) $(snaps r vzdump-qemu-102.vma)" = "2 0" ]
zurueck() { g geraet api POST /api/pve/wiederherstellen "{\"snapshot\":\"$1\",\"quelle\":\"b\",\"neue_id\":\"$2\",\"storage\":\"local-lvm\"}"; }
Q=$(snaps b vzdump-qemu-100.vma 'last|.id'); C=$(snaps b vzdump-lxc-101.tar 'last|.id')
pruef "vorhandene VM wird nicht überschrieben" nicht zurueck "$Q" 101
pruef "VM aus der Kopie beim Partner unter neuer ID" zurueck "$Q" 200
pruef "Container aus der Kopie beim Partner unter neuer ID" zurueck "$C" 201
pruef "beide Datenströme sind identisch" in_ geraet sh -c 'cmp /vm/100 /neu/qemu-200 && cmp /vm/101 /neu/lxc-201'
pruef "Snapshot ohne VM abgelehnt" nicht zurueck "$HOST" 202
pruef "Fehler von Proxmox kommt an" sh -c "docker exec $P-geraet touch /neu/voll; docker exec $P-geraet tandembackup-agent api POST /api/pve/wiederherstellen '{\"snapshot\":\"$Q\",\"quelle\":\"b\",\"neue_id\":\"203\",\"storage\":\"local-lvm\"}' 2>&1 | grep -q 'Proxmox meldet: .*kein Platz'"
fi

[ $TEIL != proxmox ] || . test/integration/fenster.sh

if [ $TEIL = sicherung ]; then
echo "== Links im Sicherungsplan"
in_ geraet sh -c 'mkdir -p /echt/cache && echo inhalt >/echt/datei && echo weg >/echt/cache/x && ln -s /echt /linkordner'
g geraet plan --ohne /linkordner/cache Dokumente 20:00 /quelle /quelle/ /linkordner /quelle
pruef "doppelte Ordner im Plan entfernt" [ "$(zst geraet '.plaene[0].pfade|join(" ")')" = "/quelle /linkordner" ]
pruef "Sicherung mit Link als Ordner" lauf_auf geraet sicherung
SNAP=$(g geraet api GET /api/snapshots | feld 'sort_by(.time)|last|.id')
pruef "Ziel des Links ist in der Sicherung, sein Ausschluss gilt" sh -c "docker exec $P-geraet tandembackup-agent dateien $SNAP /echt >$T/echt && grep -q /echt/datei $T/echt && ! grep -q cache $T/echt"
g geraet plan Dokumente 20:00 /quelle
echo "== Zweites Gerät, Deduplizierung (Kriterium 7, verkleinert auf 100 MB)"
geraet zwei; dienst zwei; anmelden zwei Rechner || bad "zweites Gerät"
in_ geraet sh -c 'head -c 100m /dev/urandom >/quelle/hundert'
in_ geraet tar cC /quelle hundert GEHEIMORDNER/gross | docker exec -i $P-zwei sh -c 'mkdir /quelle; tar xC /quelle'
pruef "falsches Passwort beim Beitreten abgelehnt" sh -c "! echo FALSCH | docker exec -i $P-zwei tandembackup-agent beitreten"
pruef "Sicherung Gerät 1" lauf_auf geraet sicherung
echo "$PW" | docker exec -i $P-zwei tandembackup-agent beitreten 2>/dev/null || bad "Beitreten"
g zwei plan Daten 21:00 /quelle
pruef "Sicherung Gerät 2" lauf_auf zwei sicherung
pruef "beide beim Partner" warte 90 synchron
mb() { docker run --rm --label $P -v $P-daten-$1:/d:ro tandembackup-werkzeug:dev du -sm /d/$2 | cut -f1; }
ma=$(mb a eigene); mz=$(mb b gast); echo "     130 MB auf beiden Geräten: eigener Node $ma MB, beim Partner $mz MB"
pruef "gleiche Daten belegen den Platz nur einmal, auch beim Partner" [ $ma -lt 145 -a $ma -gt 125 -a $mz -lt 145 ]
summen geraet /quelle >"$T/soll"

echo "== Test-Wiederherstellung und Rückweg über den eigenen Node"
pruef "Stichprobe aus der Kopie beim Partner" lauf_auf geraet testrestore
pruef "Prüfung des Repositorys" lauf_auf geraet pruefung
SNAP=$(g geraet api GET '/api/snapshots?quelle=b' | feld '[.[]|select(.hostname=="Laptop")]|sort_by(.time)|last|.id')
holen() { g geraet api POST /api/wiederherstellen "{\"snapshot\":\"$SNAP\",\"quelle\":\"b\",\"pfade\":[\"/quelle/GEHEIMORDNER\"],\"ziel\":\"/zurueck\"}" >/dev/null && sleep 1 && warte 60 ruhe geraet && docker exec $P-geraet diff -r /quelle/GEHEIMORDNER /zurueck/quelle/GEHEIMORDNER; }
pruef "Ordner aus der Kopie beim Partner über die lokale Schnittstelle wiederhergestellt" holen
pruef "Protokoll am Gerät: Sicherung mit Menge, Wiederherstellung mit Ziel" sh -c "docker exec $P-geraet tandembackup-agent protokoll >$T/prot && grep -q 'Sicherung .*erfolgreich, .*neu gespeichert' $T/prot && grep -q 'Wiederherstellung nach /zurueck, .*erfolgreich' $T/prot"
pruef "Protokoll am Node: Sicherung" warte 20 melden a "Sicherung „Dokumente“ auf „Laptop“ erfolgreich: "
pruef "Protokoll am Node: Wiederherstellung ohne Pfad" warte 20 melden a "Wiederherstellung aus der Kopie beim Partner auf „Laptop“ erfolgreich: "

echo "== Agent (Kriterium 11)"
in_ wirt-a nmap -Pn -n -T4 --min-rate 3000 -p- -oG - "$(docker inspect -f "{{(index .NetworkSettings.Networks \"$P-a\").IPAddress}}" $P-geraet)" >"$T/scan" 2>&1
pruef "Agent öffnet im Netz keinen Port" sh -c "grep -q 'Status: Up' $T/scan && ! grep -q '/open/' $T/scan"
pruef "lokale Schnittstelle nur für root" sh -c "! docker exec -u nobody $P-geraet tandembackup-agent zustand 2>/dev/null && ! docker exec -u nobody $P-geraet curl -s --unix-socket /var/lib/tandembackup-agent/agent.sock http://a/api/zustand"
pruef "kein Port auf localhost" sh -c "! docker exec $P-geraet curl -s http://127.0.0.1:8484/"
docker cp $P-node-a:/config/node.db "$T/x.db" >/dev/null 2>&1
pruef "Node nimmt keine Aufträge außerhalb der festen Liste an" sh -c "! docker exec $P-node-a node api POST /api/geraete/$(status a '.geraete[0].id')/auftrag/befehl"

echo "== Beide Geräte sichern dieselben neuen Daten gleichzeitig"
in_ geraet sh -c 'head -c 40m /dev/urandom >/quelle/gleich'; in_ geraet cat /quelle/gleich | docker exec -i $P-zwei sh -c 'cat >/quelle/gleich'
g geraet sichern & g zwei sichern; wait $!; sleep 2; warte 60 ruhe geraet; warte 60 ruhe zwei; v=$(mb a eigene)
beide_ok() { [ "$(api a GET /api/berichte | feld '[.[]|select(.art=="sicherung")]|sort_by(.id)|.[-2:]|map("\(.geraet) \(.ok)")|unique|length')" = 2 ] && [ "$(api a GET /api/berichte | feld '[.[]|select(.art=="sicherung")]|sort_by(.id)|.[-2:]|map(.ok==true or .ok==1)|all')" = true ]; }
pruef "beide gleichzeitigen Sicherungen erfolgreich" beide_ok
pruef "Aufräumen danach" lauf_auf geraet wartung
echo "     vor dem Aufräumen $v MB, danach $(mb a eigene) MB"
pruef "nach dem Aufräumen liegt alles nur einmal da" [ $(mb a eigene) -lt 190 ]
warte 60 synchron || bad "Kopie beim Partner"
summen geraet /quelle >"$T/soll"

echo "== Kein Klartext auf den Nodes (Kriterium 2)"
for s in a b; do docker logs $P-node-$s >"$T/log-$s" 2>&1; docker logs $P-netz-$s >>"$T/log-$s" 2>&1; done
suche() { docker run --rm --label $P -v $P-daten-$1:/x/daten:ro -v $P-config-$1:/x/config:ro -v $P-state-$1:/x/state:ro -v "$T/log-$1:/x/log:ro" tandembackup-werkzeug:dev grep -raclE "$2" /x; }
for s in a b; do pruef "Node $s: weder Inhalte noch Dateinamen noch Passwort" nicht suche $s "GEHEIM|/quelle|$PW"; done
suche a "Laptop" >"$T/fund"; pruef "Gegenprobe: die Suche findet den Gerätenamen in der Datenbank" grep -q config "$T/fund"

echo "== Totalverlust (Kriterium 1)"
docker rm -fv $P-node-a $P-netz-a $P-geraet-x >/dev/null 2>&1; docker volume rm $P-daten-a $P-config-a >/dev/null
docker stop -t 2 $P-node-b >/dev/null; docker exec $P-geraet sh -c "echo '$IP4 node.example.com' >>/etc/hosts"
platte b gast snapshots >"$T/liste1" 2>&1; ID=$(platte b gast snapshots --host Laptop --json 2>/dev/null | feld 'sort_by(.time)|last|.id')
platte b gast restore "$ID" --target /t/neu >"$T/aus1" 2>&1
# restic lief als root. Summen und Aufräumen deshalb auch im Container.
docker run --rm --label $P --network none -v "$T:/t" tandembackup-werkzeug:dev sh -c 'cd /t/neu/quelle && find . -type f | sort | xargs sha256sum; rm -rf /t/neu' >"$T/ist"
pruef "nur Platte des Partners, Notfallblatt und normales restic: alle Prüfsummen gleich" cmp "$T/soll" "$T/ist"
docker rm -f $P-geraet >/dev/null
echo; [ $FEHLER = 0 ] && echo "Alle Prüfungen bestanden." || { echo "$FEHLER Prüfung(en) gescheitert."; tail -n 20 "$T/log-a" "$T/aus1"; exit 1; }
exit 0
fi

if [ $TEIL = schutz ]; then
echo "== Abbruch der Weiterleitung an beliebiger Stelle (Kriterium 8)"
api a PATCH /api/einstellungen '{"bandbreite_tag":14000,"bandbreite_nacht":14000}' >/dev/null || bad Bandbreite
in_ geraet sh -c 'head -c 60m /dev/urandom >/quelle/neu'
lauf_auf geraet sicherung >/dev/null || bad "Sicherung"
heil=0; mitten=0
for pause in 1.5 .3 2.2 .8 1.7; do
  sleep $pause; docker kill $P-node-a >/dev/null
  platte b gast check >"$T/check" 2>&1 && heil=$((heil+1)) || cat "$T/check"
  n=$(docker run --rm --label $P -v $P-daten-b:/d:ro tandembackup-werkzeug:dev du -sm /d/gast | cut -f1); echo "     Kopie nach Abbruch: $n MB"; [ $n -gt 32 ] && [ $n -lt 90 ] && mitten=$((mitten+1))
  docker start $P-node-a >/dev/null; warte 30 api a GET /api/status
done
pruef "nach jedem von 5 Abbrüchen besteht die Kopie restic check" [ $heil = 5 ]
pruef "Abbrüche lagen wirklich mitten in der Übertragung" [ $mitten -ge 2 ]
api a PATCH /api/einstellungen '{"bandbreite_tag":0,"bandbreite_nacht":0}' >/dev/null
pruef "der nächste Lauf setzt fort und wird fertig" warte 60 synchron

echo "== Beschädigte Dateien (Kriterium 9)"
eine() { docker run --rm --label $P -v $P-daten-$1:/d tandembackup-werkzeug:dev sh -c "f=\$(ls -S /d/$2/$REPO/data/*/* | sed -n ${3}p); chmod u+w \$f; printf XXXX | dd of=\$f bs=1 seek=1000 conv=notrunc 2>/dev/null; echo \${f##*/}"; }
heile() { docker run --rm --label $P -v $P-daten-$1:/d:ro tandembackup-werkzeug:dev sh -c "cd /d/$2/$REPO/data; for f in */*; do [ \$(sha256sum <\$f | cut -d' ' -f1) = \${f##*/} ] || { echo kaputt \$f; exit 1; }; done; ls */$3"; }
X=$(eine a eigene 1)
pruef "Gegenprobe: Datei auf A ist beschädigt" nicht heile a eigene $X
api a POST /api/jetzt/pruefen >/dev/null
pruef "A repariert sie aus der Kopie beim Partner" heile a eigene $X
X=$(eine b gast 2); api b POST /api/jetzt/pruefen >/dev/null; api a POST /api/jetzt/weiterleiten >/dev/null
pruef "Schaden in der Kopie beim Partner: beiseitegelegt und neu übertragen" warte 30 heile b gast $X

echo "== Gestohlene Zugangsdaten (Kriterium 6)"
ZID=$(in_ geraet jq -r .zugang.id /var/lib/tandembackup-agent/agent.json); ZTOK=$(in_ geraet jq -r .zugang.token /var/lib/tandembackup-agent/agent.json)
SN=$(docker run --rm --label $P -v $P-daten-a:/d:ro tandembackup-werkzeug:dev ls /d/eigene/$REPO/snapshots | head -1)
code() { docker exec $P-geraet curl -s -o /dev/null -w '%{http_code}' --resolve node.example.com:$WEB:$IP4 -u "$ZID:$ZTOK" "$@"; }
B=https://node.example.com:$WEB
pruef "Gerät darf lesen" [ "$(code $B/r/$REPO/snapshots/)" = 200 ]
pruef "Gerät darf nicht löschen" [ "$(code -X DELETE $B/r/$REPO/snapshots/$SN)" = 403 ]
pruef "… auch nicht mit erfundenem Wartungszugang" [ "$(code -X DELETE -H 'X-TB-Fenster: x' $B/r/$REPO/snapshots/$SN)" = 403 ]
pruef "… und nicht beim Partner" [ "$(code -X DELETE $B/b/$REPO/snapshots/$SN)" = 403 ]
pruef "Gerät kommt nicht in ein fremdes Repository" [ "$(code $B/r/0123456789abcdef/config)" = 403 ]
pruef "Gerät kommt nicht in die Verwaltung" [ "$(code $B/api/status)" = 401 ]
GT=$(docker run --rm --label $P --entrypoint sh -v $P-config-a:/c:ro tandembackup-geraet:dev -c "mkdir /k; cp /c/node.db* /k; sqlite3 /k/node.db 'SELECT * FROM werte'" | grep -oE '"gast_token":"[0-9a-f]{40}"' | grep -oE '[0-9a-f]{40}')
gc() { in_ wirt-a curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $GT" "$@"; }
pruef "Zugang des anderen Nodes: lesen ja" [ "$(gc "http://[$TB]:$STATUS/v1/gast/$REPO/snapshots/")" = 200 ]
pruef "Zugang des anderen Nodes: löschen nein" [ "$(gc -X DELETE "http://[$TB]:$STATUS/v1/gast/$REPO/snapshots/$SN")" = 403 ]
pruef "ohne gültigen Zugang gar nichts" [ "$(in_ wirt-a curl -s -o /dev/null -w '%{http_code}' "http://[$TB]:$STATUS/v1/gast/$REPO/snapshots/")" = 401 ]
api a PATCH /api/geraete/$ZID '{"gesperrt":true}' >/dev/null
pruef "gesperrtes Gerät kommt nicht mehr hinein" [ "$(code $B/r/$REPO/config)" = 401 ]
api a PATCH /api/geraete/$ZID '{"gesperrt":false}' >/dev/null

fi

if [ $TEIL = platte ]; then
echo "== Kontingent, volle und fehlende Platte (Kriterium 10)"
api b PATCH /api/einstellungen '{"gast_limit_gb":0}' >/dev/null
in_ geraet sh -c 'head -c 5m /dev/urandom >/quelle/mehr'; lauf_auf geraet sicherung >/dev/null || bad "Sicherung trotz Kontingent"
pruef "Kontingent erschöpft: Meldung auf der eigenen Seite" warte 20 melden a "Beim Partner ist kein Platz mehr"
pruef "Kontingent erschöpft: Meldung beim Partner" melden b "Kontingent des Partners ist erschöpft"
pruef "vorhandene Kopie bleibt intakt" platte b gast check
api b PATCH /api/einstellungen '{"gast_limit_gb":500}' >/dev/null; api a POST /api/jetzt/weiterleiten >/dev/null
pruef "nach Erhöhung läuft es von selbst weiter" warte 80 synchron
# Platte nicht eingehängt: leerer Ordner statt Datenträger
docker rm -f $P-node-a >/dev/null; docker volume create --label $P $P-leer >/dev/null
DATEN_a=(-v $P-leer:/daten); node a "$IFA" example.com; warte 30 api a GET /api/status
pruef "Platte fehlt: Sicherung scheitert" nicht lauf_auf geraet sicherung "1 "
pruef "Platte fehlt: klare Meldung" melden a "nicht eingehängt"
pruef "Platte fehlt: nichts auf den falschen Datenträger geschrieben" sh -c "[ \$(docker run --rm --label $P -v $P-leer:/d:ro tandembackup-werkzeug:dev find /d -type f | wc -l) = 0 ]"
# Fast volle Platte: 1 GiB Reserve und rund 20 MB darüber
docker rm -f $P-node-a >/dev/null
DATEN_a=(--tmpfs /daten:size=1080m,uid=10001,mode=0700); node a "$IFA" example.com; warte 30 api a GET /api/status
docker run --rm --label $P -v $P-daten-a:/d:ro tandembackup-werkzeug:dev tar cC /d eigene .tandembackup-datentraeger | docker exec -i $P-node-a tar xC /daten || bad "Platte vorbereiten"
in_ geraet sh -c 'head -c 60m /dev/urandom >/quelle/zuviel'
pruef "Platte voll: Sicherung scheitert" nicht lauf_auf geraet sicherung "1 "
pruef "Platte voll: klare Meldung" melden a "Backup-Datenträger ist voll"
in_ node-a tar cC /daten eigene | tar xC "$T" 2>/dev/null
pruef "Platte voll: vorhandene Sicherungen intakt" docker run --rm --label $P --network none --entrypoint restic -v "$T/eigene:/e:ro" -e RESTIC_PASSWORD="$PW" tandembackup-geraet:dev -r /e/$REPO --no-lock --no-cache check
docker rm -f $P-node-a >/dev/null; DATEN_a=(-v $P-daten-a:/daten); node a "$IFA" example.com; warte 40 beide
in_ geraet rm /quelle/zuviel

echo "== Beschädigung vor der Weiterleitung (Kriterium 9)"
warte 40 synchron; docker pause $P-node-b >/dev/null
in_ geraet sh -c 'head -c 20m /dev/urandom >/quelle/frisch'; lauf_auf geraet sicherung >/dev/null || bad "Sicherung"
X=$(docker run --rm --label $P -v $P-daten-a:/d tandembackup-werkzeug:dev sh -c "f=\$(ls -t /d/eigene/$REPO/data/*/* | head -1); chmod u+w \$f; printf XXXX | dd of=\$f bs=1 seek=100 conv=notrunc 2>/dev/null; echo \${f##*/}")
docker unpause $P-node-b >/dev/null; api a POST /api/jetzt/weiterleiten >/dev/null
pruef "beschädigte Datei wird gemeldet" warte 60 melden a "Sie wird nicht weitergegeben"
pruef "… und nicht weitergegeben" sh -c "! docker run --rm --label $P -v $P-daten-b:/d:ro tandembackup-werkzeug:dev sh -c 'ls /d/gast/$REPO/data/*/$X'"
pruef "Kopie beim Partner bleibt intakt" platte b gast check
fi

if [ $TEIL = wartung ]; then
echo "== Aufräumen auf beiden Seiten"
ZID=$(in_ geraet jq -r .zugang.id /var/lib/tandembackup-agent/agent.json); ZTOK=$(in_ geraet jq -r .zugang.token /var/lib/tandembackup-agent/agent.json)
# Angreifer mit vollständigen Gerätedaten: normales restic direkt am Node
boese() { docker exec -e RESTIC_PASSWORD="$PW" $P-geraet restic --retry-lock 1m -r "rest:https://$ZID:$ZTOK@node.example.com:$WEB/r/$REPO/" "$@"; }
docker exec $P-geraet sh -c "echo '$IP4 node.example.com' >>/etc/hosts"
alt=$(date -d '-3 hours' '+%F %T' 2>/dev/null); ZEIT=$(docker exec $P-geraet date '+%z')
in_ geraet sh -c 'mkdir /alt; head -c 20m /dev/urandom >/alt/weg'
alt=$(in_ geraet sh -c 'date -d "@$(($(date +%s)-10800))" "+%F %T"')
boese backup --host Laptop --time "$alt" /alt >/dev/null 2>&1 || bad "alte Sicherung"
in_ geraet sh -c 'head -c 1m /dev/urandom >/alt/weg'
boese backup --host Laptop /alt >/dev/null 2>&1 || bad "neue Sicherung"
warte 60 synchron || bad "Weiterleitung"
api a PATCH /api/einstellungen '{"aufbewahrung":"1h"}' >/dev/null; warte 15 sh -c "docker exec $P-geraet tandembackup-agent zustand --json | grep -q '\"behalten\":\"1h\"'" || bad "Regel nicht übernommen"
n() { docker run --rm --label $P -v $P-daten-$1:/d:ro tandembackup-werkzeug:dev sh -c "ls /d/$2/$REPO/snapshots | wc -l"; }
mb() { docker run --rm --label $P -v $P-daten-$1:/d:ro tandembackup-werkzeug:dev du -sm /d/$2 | cut -f1; }
SA=$(n a eigene)
echo "     vorher: $(n a eigene) Snapshots, $(mb a eigene) MB; Partner $(n b gast), $(mb b gast) MB"
pruef "Wartung durch das Verwaltungsgerät" lauf_auf geraet wartung
pruef "alter Snapshot weg, Platz frei" [ "$(n a eigene)" = $((SA-1)) -a "$(mb a eigene)" -lt 40 ]
# Der Node stößt die erste Wartung auch selbst an. Dann gibt es zwei Rückfallstände, einer muss vollständig sein.
staende() { docker run --rm --label $P -v $P-daten-a:/d:ro tandembackup-werkzeug:dev sh -c "for d in /d/rueckfall/eigene-$REPO/*/; do ls \$d/snapshots | wc -l; done"; }
staende >"$T/staende"; pruef "Rückfallstand hält den alten Stand" grep -qx "$SA" "$T/staende"
sleep 3; pruef "beim Partner ohne bestätigten Schlüssel nichts gelöscht" [ "$(n b gast)" = $SA ]
C=$(status a '.repos[0].code'); pruef "beide Seiten zeigen denselben Schlüssel-Prüfcode" [ -n "$C" -a "$C" = "$(status b '.partner.repos[0].code')" ]
api b POST /api/partner/schluessel/$REPO "{\"text\":\"$C\"}" >/dev/null; sleep 6; api a POST /api/jetzt/weiterleiten >/dev/null; sleep 3
pruef "Löschung beim Partner erst in dessen Wartungsfenster" [ "$(n b gast)" = $SA ]
api b POST /api/jetzt/aufraeumen >/dev/null
pruef "danach auch beim Partner aufgeräumt" [ "$(n b gast)" = $((SA-1)) -a "$(mb b gast)" -lt 40 ]
pruef "Kopie beim Partner besteht restic check" platte b gast check --read-data
RF=$(docker run --rm --label $P -v $P-daten-b:/d:ro tandembackup-werkzeug:dev sh -c "cd /d; ls -d rueckfall/gast-$REPO/*")
rueck() { docker run --rm --label $P --network none --entrypoint restic -v $P-daten-b:/platte:ro -e RESTIC_PASSWORD="$PW" tandembackup-geraet:dev -r /platte/$RF --no-lock --no-cache check --read-data; }
pruef "Rückfallstand beim Partner ist ein vollständiges Repository" rueck

echo "== Gefälschte Zeiten (Kriterium 6)"
boese backup --host Laptop --time '2040-01-01 00:00:00' /alt >"$T/boese" 2>&1 || { bad "gefälschte Sicherung"; sed 's/^/     | /' "$T/boese"; }
vor=$(n a eigene)
pruef "Wartung bricht bei Snapshot aus der Zukunft ab" lauf_auf geraet wartung "0 auffaellige_zeit"
pruef "nichts gelöscht" [ "$(n a eigene)" = "$vor" ]
pruef "Meldung in der Oberfläche" sh -c "docker exec $P-node-a node api GET /api/ereignisse | grep -q 'auffälligem Datum'"
g geraet api POST /api/akzeptieren >/dev/null || bad Akzeptieren

echo "== Übernommener Node verschweigt Snapshots"
docker run --rm --label $P -v $P-daten-a:/d tandembackup-werkzeug:dev sh -c "cd /d/eigene/$REPO/snapshots; rm -f \$(ls | head -1)"
pruef "Verwaltungsgerät bemerkt fehlende Snapshots und signiert nichts" lauf_auf geraet wartung "0 snapshots_fehlen"

echo "== Smartphone mit eigenem Repository"
api a POST /api/geraete/android '{"name":"Handy"}' >"$T/handy"; HN=$(feld .nutzer <"$T/handy"); HP=$(feld .passwort <"$T/handy"); HA=$(feld .adresse <"$T/handy")
handy() { docker exec -e RESTIC_PASSWORD=handy-passwort -e RESTIC_REST_USERNAME=$HN -e RESTIC_REST_PASSWORD=$HP $P-geraet restic -r "rest:$HA" "$@"; }
handy_sichert() { handy init && handy backup /alt; }
pruef "normales restic mit den angezeigten Zugangsdaten sichert" handy_sichert
pruef "Handy-Sicherung kommt beim Partner an" warte 60 synchron
pruef "Handy kann nichts löschen" nicht handy forget latest
fi
