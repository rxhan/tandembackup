# Wird von kern.sh eingebunden: Node B zieht mit leerer Platte auf ein neues Gerät um,
# genau mit den Schritten aus docs/HANDBUCH.md, Abschnitt „Node ersetzen“.
echo "== Ausgangslage: auch der Partner sichert ein eigenes Gerät"
IP4B=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$P-b\").IPAddress}}" $P-wirt-b)
start pi "${V6[@]}" --network $P-b -e TB_AGENT_TAKT=2s -e SSL_CERT_FILE=/ca.pem tandembackup-geraet:dev; docker cp "$T/ca.pem" $P-pi:/ca.pem >/dev/null 2>&1
warte 60 sh -c "docker exec $P-node-b sh -c 'echo | openssl s_client -connect 127.0.0.1:$WEB -servername node.example.org 2>/dev/null | openssl x509 -noout -issuer' | grep -q Pebble" || bad "kein Zertifikat B"
dienst pi; in_ pi sh -c 'mkdir /quelle; head -c 2m /dev/urandom >/quelle/eigenes'
pi_koppelt() { g pi koppeln --ip "$IP4B" --name pi node.example.org "$(api b POST /api/geraete/code '{"eigenes_repo":false}' | feld .code)" && g pi neu && g pi plan Daten 20:00 /quelle && g pi notfallblatt /tmp/blatt.html && g pi bestaetigen "$(in_ pi grep -o 'class="p">[0-9]*<' /tmp/blatt.html | sed 's/.*>\(.*\)</\1/' | tail -1)"; }
pruef "Gerät beim Partner eingerichtet" pi_koppelt
pruef "und gesichert" sh -c "i=0; until [ \"\$(docker exec $P-node-b node api GET /api/berichte | docker exec -i $P-geraet jq 'map(select(.ok==1))|length')\" -gt 0 ]; do i=\$((i+1)); [ \$i -lt 90 ] || exit 1; sleep 1; done"
RPI=$(zst pi .repo)
# Vergleicht Namen und Größen aller Dateien eines Repositorys auf beiden Datenträgern, nicht nur die Anzeige.
gleich() { docker run --rm --label $P -v $P-daten-a:/a:ro -v $P-daten-b:/b:ro tandembackup-werkzeug:dev sh -c "l() { cd \$1 && find config keys index snapshots data -type f -exec stat -c '%n %s' {} + | sort; }; x=\$(l /a/$1/$3) && y=\$(l /b/$2/$3) && [ -n \"\$x\" ] && [ \"\$x\" = \"\$y\" ]"; }
pruef "Kopie von A liegt beim Partner" warte 60 gleich eigene gast $REPO; pruef "Kopie des Partners liegt bei A" warte 60 gleich gast eigene $RPI

echo "== Alter Node: Konfiguration, Schlüssel und eigene Sicherungen mitnehmen"
KPW="ein langes Testpasswort"
api b POST /api/konfig/export "{\"passwort\":\"$KPW\"}" >"$T/konfig.age"
pruef "Konfiguration gesichert" sh -c "head -c 21 $T/konfig.age | grep -q age-encryption.org"
pruef "WireGuard-Schlüssel aus dem Container kopiert" docker cp $P-netz-b:/state/private.key "$T/private.key"
alt=$(in_ netz-b netz schluessel)
docker stop -t 2 $P-node-b $P-netz-b >/dev/null
docker run --rm --label $P -v $P-daten-b:/b:ro -v "$T:/t" tandembackup-werkzeug:dev cp -a /b/eigene /t/eigene
docker rm -f $P-node-b $P-netz-b >/dev/null; in_ wirt-b sh -c 'ip link del tb0 2>/dev/null; true'
docker volume rm $P-state-b $P-config-b $P-sock-b $P-daten-b >/dev/null || bad "alte Volumes"
for v in state config sock daten; do docker volume create --label $P $P-$v-b >/dev/null; done

echo "== Neuer Node: nur die Konfiguration"
laden() { docker run --rm -i --label $P --network none -v $P-config-b:/config -e TB_KONFIG_PASSWORT="$KPW" tandembackup-node:dev konfig-laden <"$T/konfig.age"; }
docker run --rm --label $P -v $P-daten-b:/b -v "$T:/t" tandembackup-werkzeug:dev sh -c 'cp -a /t/eigene /b/ && chown -R 10001:10001 /b; rm -r /t/eigene'
netz b "$IFB"; pruef "Konfiguration eingespielt" laden; node b "$IFB" example.org
pruef "Node startet mit den alten Einstellungen" warte 30 sh -c "docker exec $P-node-b node api GET /api/geraete | grep -q '\"name\":\"pi\"'"
pruef "neuer Node hat einen anderen WireGuard-Schlüssel" [ "$(in_ netz-b netz schluessel)" != "$alt" ]
ohne_tunnel() { sleep 20; nicht status_ab; }
pruef "ohne den alten Schlüssel kein Tunnel" ohne_tunnel

echo "== Neuer Node: Schlüssel übernehmen, Datenträger anmelden"
docker stop -t 2 $P-node-b $P-netz-b >/dev/null
pruef "Schlüssel in den Container kopiert" docker cp "$T/private.key" $P-netz-b:/state/private.key
# docker cp behält den Besitzer. Ohne Root gestartet (CI) gehörte der Schlüssel sonst dem falschen Benutzer.
docker run --rm --label $P -v $P-state-b:/s tandembackup-werkzeug:dev chown root:root /s/private.key
docker start $P-netz-b $P-node-b >/dev/null
pruef "alter Schlüssel gilt wieder" warte 20 sh -c "[ \"\$(docker exec $P-netz-b netz schluessel)\" = '$alt' ]"
pruef "Tunnel steht ohne neue Kopplung" warte 60 beide
[ $FEHLER = 0 ] || { echo "Umzug gescheitert"; docker logs $P-netz-b 2>&1 | tail -n 5; docker logs $P-node-b 2>&1 | tail -n 15; exit 1; }
pruef "leere Platte wird vorher nicht beschrieben" docker run --rm --label $P -v $P-daten-b:/b:ro tandembackup-werkzeug:dev sh -c '[ ! -e /b/gast ]'
# Langsam senden, damit sich die Anzeige während der Übertragung prüfen lässt
api a PATCH /api/einstellungen '{"bandbreite_tag":3000,"bandbreite_nacht":3000}' >/dev/null || bad Bandbreite
t0=$SECONDS; api b POST /api/speicher >/dev/null || bad "Datenträger anmelden"
pruef "leerer Datenträger: belegter Platz beginnt bei null" [ "$(status b .partner.gast_belegt)" -lt 5000000 ]
api a POST /api/jetzt/weiterleiten >/dev/null
unterwegs() { [ "$(status a '[.geraete[0].beim_partner,([.repos[].rueckstand]|add)>0]|tostring')" = "[0,true]" ] && nicht gleich eigene gast $REPO; }
pruef "A zeigt die Kopie nicht mehr als vorhanden an" warte 15 unterwegs
pruef "und steht nicht auf Grün" [ "$(status a .ampel.stufe)" = gelb ]
pruef "A warnt vor den fehlenden Ständen" melden a "Stände, die dort schon lagen"
api a PATCH /api/einstellungen '{"bandbreite_tag":0,"bandbreite_nacht":0}' >/dev/null
pruef "Kopie von A kommt vollständig von selbst neu" warte 120 gleich eigene gast $REPO; echo "     Dauer: $((SECONDS-t0)) s"
pruef "danach wieder als vorhanden angezeigt" warte 20 synchron
pruef "sie besteht restic check mit allen Daten" platte b gast check --read-data
pruef "eigenes Repository des Partners unverändert" gleich gast eigene $RPI
belegt() { local b a; b=$(docker run --rm --label $P -v $P-daten-b:/b:ro tandembackup-werkzeug:dev du -sk /b/gast | cut -f1); a=$(($(status b .partner.gast_belegt)/1024)); echo "gemessen $b kB, Anzeige $a kB"; [ $a -le $((b*11/10)) ] && [ $a -ge $((b*9/10)) ]; }
pruef "Platz für den Partner stimmt mit dem Datenträger überein" belegt

echo "== Alltag danach"
in_ geraet sh -c 'echo neu >/quelle/nach-umzug'; in_ pi sh -c 'echo neu >/quelle/nach-umzug'
pruef "A sichert und überträgt" lauf_auf geraet sicherung; pruef "angekommen" warte 60 gleich eigene gast $REPO
pi_sichert() { local v; v=$(zst pi '.letzte.Daten'); g pi sichern && warte 60 sh -c "[ \"\$(docker exec $P-pi tandembackup-agent api GET /api/zustand | docker exec -i $P-geraet jq .letzte.Daten)\" != $v ]" && warte 20 ruhe pi; }
pruef "Gerät des Partners sichert ohne Änderung weiter" pi_sichert; pruef "bei A angekommen" warte 60 gleich gast eigene $RPI
pruef "und stellt aus der Kopie bei A wieder her" g pi wiederherstellen --partner "$(g pi api GET '/api/snapshots?quelle=b' | feld 'sort_by(.time)|last|.id')" --ziel /zurueck
pruef "Dateien identisch" in_ pi cmp /quelle/eigenes /zurueck/quelle/eigenes

echo "== Schlüssel verloren: neu koppeln"
docker stop -t 2 $P-node-b $P-netz-b >/dev/null
docker run --rm --label $P -v $P-state-b:/s tandembackup-werkzeug:dev rm /s/private.key
docker start $P-netz-b $P-node-b >/dev/null; warte 30 api b GET /api/status
pruef "neue Einladung und Antwort, derselbe Prüfcode" koppeln
TA=$(api a GET /api/einstellungen | feld .werte.tunnel); TB=$(api a GET /api/einstellungen | feld .werte.peer_tunnel); PSK=$(in_ netz-a cat /state/psk)
pruef "Tunnel steht wieder" warte 60 beide
in_ geraet sh -c 'echo neu >/quelle/nach-kopplung'
pruef "Sicherung danach" lauf_auf geraet sicherung; pruef "Kopie wieder aktuell, nichts doppelt" warte 60 gleich eigene gast $REPO

echo "== Auch eigene verloren: Rückweg aus der Kopie beim Partner"
docker stop -t 2 $P-node-b >/dev/null
docker run --rm --label $P -v $P-daten-b:/b tandembackup-werkzeug:dev sh -c 'rm -r /b/eigene/*'
docker start $P-node-b >/dev/null; warte 30 beide
n=$(api b GET /api/berichte | feld length); g pi sichern >/dev/null
fehlschlag() { [ "$(api b GET /api/berichte | feld length)" -gt "$n" ] && [ "$(api b GET /api/berichte | feld 'sort_by(.id)|last|"\(.ok) \(.code)"')" = "0 kein_repo" ]; }
pruef "ohne eigene scheitert die Sicherung mit klarer Ursache" warte 60 fehlschlag
pruef "es kommt nicht von selbst zurück" docker run --rm --label $P -v $P-daten-b:/b:ro tandembackup-werkzeug:dev sh -c "[ ! -e /b/eigene/$RPI/config ]"
docker stop -t 2 $P-node-b >/dev/null
docker run --rm --label $P -v $P-daten-a:/a:ro -v $P-daten-b:/b tandembackup-werkzeug:dev sh -c "rm -rf /b/eigene/$RPI && cp -a /a/gast/$RPI /b/eigene/ && chown -R 10001:10001 /b"
docker start $P-node-b >/dev/null; warte 30 beide; warte 20 ruhe pi
pruef "aus gast zurückkopiert: Sicherung läuft wieder" pi_sichert; pruef "beide Seiten gleich" warte 60 gleich gast eigene $RPI
