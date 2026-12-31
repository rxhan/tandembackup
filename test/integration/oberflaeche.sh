# Wird von lauf.sh eingebunden: die Weboberfläche im echten Browser, das Gerät über die Kommandozeile.
for s in a b; do warte 40 api $s GET /api/einstellungen || bad "Node $s"; done
api b POST /api/speicher >/dev/null
IP4=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$P-a\").IPAddress}}" $P-wirt-a)
docker exec $P-werk curl -skf https://172.31.$((240+G)).3:15000/roots/0 >>"$T/ca.pem"; docker cp "$T/ca.pem" $P-geraet:/ca.pem >/dev/null 2>&1
in_ geraet sh -c 'mkdir -p /quelle/Fotos; echo hallo >/quelle/Fotos/a.txt; head -c 5m /dev/urandom >/quelle/Fotos/b.bin'
docker exec -d $P-geraet sh -c 'tandembackup-agent dienst >/tmp/agent.log 2>&1'
CODE=$(docker logs $P-node-a 2>&1 | grep -o 'Einmalcode ein: .*' | sed 's/.*: //')
BILDER=${BILDER:-$T/bilder}; mkdir -p "$BILDER"; chmod 777 "$BILDER"
rm -f "$BILDER"/{code.txt,geraet-fertig,einladung.txt,antwort.txt}
# Der Browser läuft im Netz des Geräts: So erreicht er den Node wie jedes Gerät im Heimnetz.
start browser --network container:$P-geraet -v "$PWD/test/integration/browser:/b/t:ro" -v "$BILDER:/bilder" -e CODE="$CODE" -e IP4="$IP4" -e WEB=$WEB tandembackup-browser:dev
b() { docker exec $P-browser node t/test.mjs "$@"; }
echo "== Assistent im Browser, jeweils gültige und ungültige Werte (Kriterium 12)"
( warte 90 [ -s "$BILDER/einladung.txt" ] && sleep .3 && api b POST /api/partner/annehmen "{\"text\":\"$(cat "$BILDER/einladung.txt")\"}" | feld .text >"$T/antwort" && mv "$T/antwort" "$BILDER/antwort.txt" ) &
# Der Assistent am Gerät im echten Terminal. Jede Antwort erst, wenn die Frage dasteht.
am_geraet() {
  warte 120 [ -s "$BILDER/code.txt" ] || return 1
  local F="$T/dialog" i; mkfifo "$T/ein"; docker exec -i $P-geraet socat - EXEC:'tandembackup-agent einrichten',pty,setsid,ctty,stderr <"$T/ein" >"$F" 2>&1 & exec 7>"$T/ein"
  antwort() { for i in $(seq 100); do [ "$(grep -c "$1" "$F")" -ge "${3:-1}" ] && { echo "$2" >&7; return; }; sleep .1; done; echo "FAIL Dialog: „$1“ fehlt"; return 1; }
  antwort "Adresse des Nodes" node.example.com && antwort "Kopplungscode:" AAAAA-AAAAA && antwort "Name dieses" Laptop && antwort "IP-Adresse" "$IP4" &&
  antwort "Adresse des Nodes" "" 2 && antwort "Kopplungscode:" "$(cat "$BILDER/code.txt")" 2 && antwort "Name dieses" "" 2 && antwort "IP-Adresse" "$IP4" 2 &&
  antwort "eitreten" n && antwort "Datei zum Drucken" "" && antwort "Prüfcode vom" 1 && antwort "Prüfcode vom" "$(sleep .5; sed -n 's/.*Prüfcode:  *\([0-9]\{6\}\).*/\1/p' "$F")" 2 &&
  antwort "Ordner (leer" /gibtsnicht && antwort "Ordner (leer" /quelle 2 && antwort "Ordner (leer" "" 3 && antwort "Uhrzeit" 25:00 &&
  antwort "Ordner (leer" /quelle 4 && antwort "Ordner (leer" "" 5 && antwort "Uhrzeit" 20:00 2 && antwort "Fertig. Sicherungen" ""
  exec 7>&-
  pruef "Gerät: falscher Kopplungscode abgelehnt, danach gekoppelt" sh -c "grep -q 'Der Kopplungscode ist falsch' $F && docker exec $P-geraet tandembackup-agent zustand --json | grep -q '\"gekoppelt\":true'"
  pruef "Gerät: falscher Prüfcode abgelehnt" grep -q 'Der Prüfcode stimmt nicht' "$F"
  pruef "Gerät: unbekannter Ordner und falsche Uhrzeit abgelehnt" sh -c "grep -q 'Diesen Ordner gibt es nicht' $F && grep -q 'Uhrzeit wie 20:30' $F"
  pruef "Gerät: Einrichtung im Terminal abgeschlossen" sh -c "docker exec $P-geraet tandembackup-agent plaene | grep -q 'Daten.*20:00.*/quelle'"
  touch "$BILDER/geraet-fertig"
}
( FEHLER=0; am_geraet >"$T/dialogpruefung" 2>&1 || echo "FAIL Dialog am Gerät" >>"$T/dialogpruefung"; touch "$BILDER/geraet-fertig" ) & DIALOG=$!
b assistent | tee "$T/b1"; FEHLER=$((FEHLER+$(grep -c '^FAIL' "$T/b1"))); grep -q '^FERTIG' "$T/b1" || bad "Browserlauf abgebrochen"
wait $DIALOG; cat "$T/dialogpruefung"; n=$(grep -c '^FAIL' "$T/dialogpruefung"); FEHLER=$((FEHLER+n)); [ $n = 0 ] || cat "$T/dialog"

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
GO="172.31.$((240+G)).2"
sagt "Gotify nicht erreichbar" benachrichtigung '{"gotify_url":"https://[2001:db8:ffff::9]:9","gotify_token":"geheim"}' 'nicht erreichbar'
pruef "Fehlertext verrät den Token nicht" nicht grep -q geheim "$T/frage"
sagt "Gotify: ohne Verschlüsselung abgelehnt" benachrichtigung '{"gotify_url":"http://gotify.example.com","gotify_token":"app-token"}' 'Gotify-Servers mit https'
sagt "Gotify: Ziel im Heimnetz gesperrt" benachrichtigung "{\"gotify_url\":\"https://$GO\",\"gotify_token\":\"app-token\"}" 'keine öffentliche Adresse'
sagt "Weboberfläche: Name in fremder Domain" apikey '{"web_hostname":"web.example.net"}' 'in keiner Domain dieses IONOS-Kontos'
sagt "Weboberfläche: Name unbekannt" web '{"web_hostname":"web.innen.example.com"}' 'findet den Namen nicht'
sagt "Mailserver nicht erreichbar" benachrichtigung '{"smtp_server":"127.0.0.1:9","mail_von":"a@example.com","mail_an":"b@example.com"}' '"stufe":"fehler"'
docker pause $P-fakes >/dev/null
frage apikey '{}' >"$T/f1" & x=$!; api a POST /api/pruefen/dyndns '{}' >"$T/f2" & y=$!; api a POST /api/pruefen/aaaa '{}' >"$T/f3" & z=$!; api a POST /api/pruefen/partner_dns '{}' >"$T/f4" & wait $x $y $z $!
docker unpause $P-fakes >/dev/null
for i in 1 2 3 4; do pruef "IONOS/DNS nicht erreichbar, Prüfung $i meldet Fehler" grep -q '"stufe":"fehler"' "$T/f$i"; done
api a PATCH /api/einstellungen '{"assistent_fertig":true}' >/dev/null

echo "== Dashboard"
b dashboard | tee "$T/b2"; FEHLER=$((FEHLER+$(grep -c '^FAIL' "$T/b2"))); grep -q '^FERTIG' "$T/b2" || bad "Browserlauf abgebrochen"
echo "== Agent-Pakete vom Node"
laden() { in_ geraet sh -c "mkdir -p /pak && cd /pak && for f in tandembackup-agent-setup.exe tandembackup-agent_amd64.deb tandembackup-agent_arm64.deb SHA256SUMS; do curl -sfO --cacert /ca.pem --resolve node.example.com:$WEB:$IP4 https://node.example.com:$WEB/download/\$f || exit 1; done; sha256sum -c SHA256SUMS && [ \$(wc -l <SHA256SUMS) = 3 ]"; }
pruef "Pakete für Windows und Linux ohne Anmeldung, Prüfsummen stimmen" laden
pruef "andere Dateien gibt es dort nicht" sh -c "! docker exec $P-geraet curl -sfk --path-as-is https://$IP4:$WEB/download/..%2f..%2f..%2fetc%2fpasswd"
nichtoffen() { [ "$(in_ aussen curl -sk -m 3 -o /dev/null -w '%{http_code}' "https://[2001:db8:${G}a::10]:$WEB/download/SHA256SUMS")" = 000 ]; }
pruef "von außen nicht erreichbar" nichtoffen

echo "== Kommandozeile am Gerät"
g() { docker exec "$P-$1" tandembackup-agent "${@:2}"; }
ruhig() { g geraet zustand --json | grep -q '"lauf":{"aktiv":false'; }
pruef "falsche Node-Adresse abgelehnt, alte bleibt" sh -c "! docker exec $P-geraet tandembackup-agent adresse falsch.example.com:99 && docker exec $P-geraet tandembackup-agent zustand | grep -q 'Verbunden mit node.example.com'"
STAND=$(g geraet staende --partner | awk 'NR==2{print $1}')
pruef "Stand der Partnerkopie durchsuchen" sh -c "docker exec $P-geraet tandembackup-agent dateien $STAND /quelle/Fotos --partner | grep -q a.txt"
pruef "Ordner aus der Partnerkopie wiederhergestellt" g geraet wiederherstellen --partner $STAND --ziel /zurueck /quelle/Fotos
pruef "Inhalt gleich, sonst nichts wiederhergestellt" in_ geraet sh -c 'diff -r /quelle/Fotos /zurueck/quelle/Fotos && [ "$(ls /zurueck/quelle)" = Fotos ]'
pruef "unbekannter Stand meldet Fehler" nicht g geraet wiederherstellen aaaaaaaa --ziel /zurueck2
in_ geraet sh -c 'printf x >"$(printf "/quelle/Fotos/b\033[31mse")"'; VORHER=$(g geraet staende | wc -l); g geraet sichern >/dev/null
neuer() { [ "$(g geraet staende | wc -l)" -gt $VORHER ] && ruhig; }; warte 40 neuer || bad "Sicherung über die Kommandozeile"
steuer() { g geraet dateien "$(g geraet staende | awk 'NR==2{print $1}')" /quelle/Fotos >"$T/namen"; grep -qF 'b?[31mse' "$T/namen" && ! grep -q $'\033' "$T/namen"; }
pruef "Steuerzeichen in Dateinamen erreichen das Terminal nicht" steuer
holt() { docker exec $P-geraet tandembackup-agent api GET /api/zustand | feld '.plaene[]|select(.name=="Daten").nicht_nachholen'; }
pruef "Nachholen ist üblich" [ "$(holt)" = false ]
g geraet nachholen aus Daten >/dev/null; pruef "Nachholen ausgeschaltet" [ "$(holt)" = true ]
g geraet plan-aus Daten >/dev/null; pruef "Plan ausgeschaltet" sh -c "docker exec $P-geraet tandembackup-agent plaene | grep -q 'Daten.*aus'"
g geraet plan-loeschen Daten >/dev/null; pruef "Plan gelöscht" sh -c "! docker exec $P-geraet tandembackup-agent plaene | grep -q Daten"
pruef "ohne root kein Zugriff" sh -c "! docker exec -u nobody $P-geraet tandembackup-agent zustand 2>$T/nobody && grep -q sudo $T/nobody"
pruef "kein Port, auch nicht auf localhost" sh -c "! docker exec $P-geraet curl -s http://127.0.0.1:8484/"
[ $FEHLER = 0 ] || { docker logs $P-node-a 2>&1 | tail -n 15; docker exec $P-geraet tail -n 10 /tmp/agent.log; }
echo; [ $FEHLER = 0 ] && echo "Alle Prüfungen bestanden." || echo "$FEHLER Prüfung(en) gescheitert."
