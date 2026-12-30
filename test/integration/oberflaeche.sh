# Wird von lauf.sh eingebunden: beide Oberflächen im echten Browser.
for s in a b; do warte 40 api $s GET /api/einstellungen || bad "Node $s"; done
api b POST /api/speicher >/dev/null
IP4=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$P-a\").IPAddress}}" $P-wirt-a)
docker exec $P-werk curl -skf https://172.31.$((240+G)).3:15000/roots/0 >>"$T/ca.pem"; docker cp "$T/ca.pem" $P-geraet:/ca.pem >/dev/null 2>&1
in_ geraet sh -c 'mkdir -p /quelle/Fotos; echo hallo >/quelle/Fotos/a.txt; head -c 5m /dev/urandom >/quelle/Fotos/b.bin'
docker exec -d $P-geraet sh -c 'tandembackup-agent dienst >/tmp/agent.log 2>&1'
CODE=$(docker logs $P-node-a 2>&1 | grep -o 'Einmalcode ein: .*' | sed 's/.*: //'); TOKEN=$(in_ geraet sh -c 'until [ -s /var/lib/tandembackup-agent/agent.json ]; do sleep .2; done; jq -r .ui_token /var/lib/tandembackup-agent/agent.json')
BILDER=${BILDER:-$T/bilder}; mkdir -p "$BILDER"; chmod 777 "$BILDER"
# Der Browser läuft im Netz des Geräts: So erreicht er Node und lokale Oberfläche.
start browser --network container:$P-geraet -v "$PWD/test/integration/browser:/b/t:ro" -v "$BILDER:/bilder" -e CODE="$CODE" -e TOKEN="$TOKEN" -e IP4="$IP4" -e WEB=$WEB tandembackup-browser:dev
b() { docker exec $P-browser node t/test.mjs "$@"; }
echo "== Assistent im Browser, jeweils gültige und ungültige Werte (Kriterium 12)"
( warte 90 [ -s "$BILDER/einladung.txt" ] && sleep .3 && api b POST /api/partner/annehmen "{\"text\":\"$(cat "$BILDER/einladung.txt")\"}" | feld .text >"$T/antwort" && mv "$T/antwort" "$BILDER/antwort.txt" ) &
b assistent | tee "$T/b1"; FEHLER=$((FEHLER+$(grep -c '^FAIL' "$T/b1"))); grep -q '^FERTIG' "$T/b1" || bad "Browserlauf abgebrochen"

echo "== Prüfungen mit falschen und nicht erreichbaren Werten (Kriterium 12)"
frage() { api a POST /api/pruefen/$1 "$2" | tee "$T/frage"; }
sagt() { local t=$1 was=$2 json=$3 muster=$4; frage $was "$json" >/dev/null; pruef "$t" grep -q "$muster" "$T/frage"; }
sagt "API-Key gültig" apikey '{}' '"stufe":"ok"'
sagt "API-Key falsch" apikey '{"ionos_secret":"falsch"}' 'lehnt den API-Key ab'
sagt "Domain gehört nicht zum Konto" apikey '{"domain":"example.net","hostname":"node.example.net"}' 'gehört nicht zu diesem IONOS-Konto'
sagt "DNS-Eintrag gesetzt" dyndns '{}' '"stufe":"ok"'
sagt "DNS-Eintrag mit falschem Key" dyndns '{"ionos_secret":"falsch"}' 'lehnt den API-Key ab'
sagt "DNS-Eintrag in fremder Domain" dyndns '{"domain":"example.net","hostname":"node.example.net"}' 'gehört nicht zu diesem IONOS-Konto'
sagt "DNS-Eintrag zeigt auf diesen Node" aaaa '{}' '"stufe":"ok"'
fake "setze?name=alt.example.org&aaaa=2001:db8::99" >/dev/null
sagt "fremder Name: Eintrag passt nicht" aaaa '{"domain":"example.org","hostname":"alt.example.org"}' 'statt auf'
in_ wirt-a sh -c 'timeout 20 socat -u UDP6-RECV:45999 -' >/dev/null 2>&1 & sleep .5
sagt "Port belegt" wgport '{"wg_port":45999}' 'schon belegt'
sagt "Port frei" wgport '{"wg_port":45998}' 'zeigt erst die Verbindung'
sagt "Tunnel steht" tunnel '{}' '"stufe":"ok"'
sagt "Speicher gemessen" speicher '{}' 'GB frei'
GO="http://172.31.$((240+G)).2:8000"
sagt "Gotify nicht erreichbar" benachrichtigung '{"gotify_url":"http://127.0.0.1:9","gotify_token":"geheim"}' 'nicht erreichbar'
pruef "Fehlertext verrät den Token nicht" nicht grep -q geheim "$T/frage"
sagt "Gotify: falscher Token" benachrichtigung "{\"gotify_url\":\"$GO\",\"gotify_token\":\"falsch\"}" 'lehnt den App-Token ab'
sagt "Gotify: andere Webseite" benachrichtigung "{\"gotify_url\":\"$GO/liste?x=\",\"gotify_token\":\"app-token\"}" 'Gotify-Servers eingeben'
sagt "Gotify: Nachricht angenommen" benachrichtigung "{\"gotify_url\":\"$GO/\",\"gotify_token\":\"app-token\"}" '"stufe":"ok"'
sagt "Weboberfläche: Name in fremder Domain" apikey '{"web_hostname":"web.example.net"}' 'in keiner Domain dieses IONOS-Kontos'
sagt "Weboberfläche: Name unbekannt" web '{"web_hostname":"web.innen.example.com"}' 'noch nicht gefunden'
sagt "Mailserver nicht erreichbar" benachrichtigung '{"smtp_server":"127.0.0.1:9","mail_von":"a@example.com","mail_an":"b@example.com"}' '"stufe":"fehler"'
docker pause $P-fakes >/dev/null
frage apikey '{}' >"$T/f1" & x=$!; api a POST /api/pruefen/dyndns '{}' >"$T/f2" & y=$!; api a POST /api/pruefen/aaaa '{}' >"$T/f3" & z=$!; api a POST /api/pruefen/partner_dns '{}' >"$T/f4" & wait $x $y $z $!
docker unpause $P-fakes >/dev/null
for i in 1 2 3 4; do pruef "IONOS/DNS nicht erreichbar, Prüfung $i meldet Fehler" grep -q '"stufe":"fehler"' "$T/f$i"; done
api a PATCH /api/einstellungen '{"assistent_fertig":true}' >/dev/null

echo "== Dashboard und Agent-Oberfläche"
b dashboard | tee "$T/b2"; FEHLER=$((FEHLER+$(grep -c '^FAIL' "$T/b2"))); grep -q '^FERTIG' "$T/b2" || bad "Browserlauf abgebrochen"
in_ geraet diff -r /quelle/Fotos /zurueck/quelle/Fotos >/dev/null && ok "über die Oberfläche wiederhergestellt, Inhalt gleich" || bad "Wiederherstellung über die Oberfläche"
[ $FEHLER = 0 ] || { docker logs $P-node-a 2>&1 | tail -n 15; docker exec $P-geraet tail -n 10 /tmp/agent.log; }
echo; [ $FEHLER = 0 ] && echo "Alle Prüfungen bestanden." || echo "$FEHLER Prüfung(en) gescheitert."
