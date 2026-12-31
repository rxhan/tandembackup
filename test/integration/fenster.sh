# Wird von kern.sh eingebunden: das Windows-Programm unter Mono, mit echtem Agent und Node.
echo "== Windows-Programm"
BILDER=${BILDER:-$T/bilder}; mkdir -p "$BILDER"; chmod 777 "$BILDER"
start pc "${V6[@]}" --network $P-a -e TB_AGENT_TAKT=2s -e SSL_CERT_FILE=/ca.pem -e HOME=/tmp -v "$BILDER:/bilder" tandembackup-fenster:dev
docker cp "$T/ca.pem" $P-pc:/ca.pem >/dev/null 2>&1
in_ pc sh -c 'mkdir -p /quelle/Fotos /quelle/Texte; echo hallo >/quelle/Fotos/a.txt; head -c 3m /dev/urandom >/quelle/Fotos/b.bin; echo x >/quelle/Texte/c.txt; echo weg >/quelle/weg.tmp'
dienst pc
c=$(api a POST /api/geraete/code '{"eigenes_repo":true}' | feld .code)
docker exec $P-pc timeout 240 xvfb-run -a -s '-screen 0 1280x1024x24' mono /w/Pruefung.exe node.example.com "$c" "$IP4" 2>&1 | tee "$T/fenster"
n=$(grep -c '^FAIL' "$T/fenster"); FEHLER=$((FEHLER+n)); grep -q '^FERTIG' "$T/fenster" || bad "Windows-Programm abgebrochen"
pruef "nur die gewählten Dateien wiederhergestellt, Inhalt gleich" in_ pc sh -c 'diff -r /quelle/Fotos /zurueck/quelle/Fotos && [ "$(ls /zurueck/quelle)" = Fotos ]'
