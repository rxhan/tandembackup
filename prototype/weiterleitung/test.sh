#!/usr/bin/env bash
# Nachweise für Phase 0. Aufruf: test.sh <gruppe> <arbeitsverzeichnis> <basisport>
# Erwartet restic, rest-server und weiterleitung im PATH. Nutzt nur 127.0.0.1.
set -euo pipefail
export LC_ALL=C
G=$1; W=$2/$G; P=$3
mkdir -p "$W"; cd "$W"
export RESTIC_PASSWORD=nur-ein-testpasswort RESTIC_CACHE_DIR=$W/cache
A=http://127.0.0.1:$P/r; B=http://127.0.0.1:$((P+1))/r
AW=http://127.0.0.1:$((P+2))/r; BW=http://127.0.0.1:$((P+3))/r   # Wartungsinstanzen
PIDS=(); trap 'kill "${PIDS[@]}" 2>/dev/null || true' EXIT
srv() { rest-server --no-auth --listen "127.0.0.1:$1" --path "$2" "${@:3}" >>"$W/srv.log" 2>&1 & PIDS+=($!); }
srv "$P" "$W/a" --append-only; srv $((P+1)) "$W/b" --append-only
srv $((P+2)) "$W/a"; srv $((P+3)) "$W/b"
for i in 0 1 2 3; do for _ in $(seq 50); do curl -s -o /dev/null "127.0.0.1:$((P+i))/" && break; sleep .1; done; done
ok() { echo "OK   [$G] $*"; }
bad() { echo "FAIL [$G] $*"; exit 1; }
ra() { restic -q -r "rest:$A/" "$@"; }
rb() { restic -q -r "rest:$B/" "$@"; }
rnd() { mkdir -p "$(dirname "$1")"; head -c "$2" /dev/urandom >"$1"; }
sums() { (cd "$1" && find . -type f -print0 | sort -z | xargs -0 sha256sum); }
code() { curl -s -o /dev/null -w '%{http_code}' "$@"; }
count() { find "$1" -type f | wc -l; }
ra init

case $G in
abbruch)
  rnd src/eins.bin 12M; ra backup --pack-size 4 src
  weiterleitung -src "$A" -dst "$B" >fwd0.log
  rnd src/zwei.bin 24M; ra backup --pack-size 4 src
  n=0
  # Jeder Lauf schafft genau eine Datei und reißt die nächste mittendrin ab.
  while :; do
    rc=0; weiterleitung -src "$A" -dst "$B" -fail-after 1 -fail-mid >step.log || rc=$?
    rb check --no-lock >check.log 2>&1 || { cat check.log; bad "check nach Schritt $n"; }
    [ $rc = 0 ] && break
    [ $rc = 3 ] || { cat step.log; bad "unerwarteter Fehler"; }
    n=$((n+1)); [ $n -lt 60 ] || bad "kein Ende"
  done
  [ $n -ge 5 ] || bad "zu wenige Abbrüche: $n"
  ok "$n Abbrüche (je mit halb gesendeter Datei): Kopie nach jedem fehlerfrei, danach fortgesetzt"
  [ "$(find b -name '*temp*' | wc -l)" = 0 ] && ok "keine Reste halber Uploads"
  rb check --read-data --no-lock && ok "check --read-data auf Kopie"
  sums src >s1; kill "${PIDS[@]}"; mv src weg-src; mv a weg-a
  # Nur noch Datenträger von B, normales restic, Passwort:
  restic -q -r "$W/b/r" --no-cache restore latest --target out
  sums "out" | sed 's#\./.*/#./#' | sort >s2; sed 's#\./.*/#./#' s1 | sort >s1b
  cmp s1b s2 && ok "Restore nur vom Datenträger B mit normalem restic: Prüfsummen identisch"
  ;;
reihenfolge)
  rnd src/eins.bin 8M; ra backup src
  mkdir -p neu; rnd neu/zwei.bin 8M
  H="restic -q -r rest:$A/ backup $W/neu"
  weiterleitung -src "$A" -dst "$B" -between-lists "$H" >safe.log
  rb check --no-lock && ok "Sicherung während der Weiterleitung: Kopie konsistent"
  [ "$(count b/r/snapshots)" = 1 ] && ok "neuer Snapshot wartet auf nächsten Lauf"
  # Gegenprobe mit falscher Listenreihenfolge, frisches Ziel:
  rnd neu/drei.bin 8M
  weiterleitung -src "$A" -dst "http://127.0.0.1:$((P+1))/falsch" -naive-order -between-lists "$H" >naive.log
  if restic -q -r "rest:http://127.0.0.1:$((P+1))/falsch/" check --no-lock >naive-check.log 2>&1
  then bad "Gegenprobe hätte scheitern müssen"; else ok "Gegenprobe: falsche Listenreihenfolge erzeugt defekte Kopie"; fi
  ;;
schutz)
  rnd src/eins.bin 12M; ra backup --pack-size 4 src
  weiterleitung -src "$A" -dst "$B" >fwd.log
  for t in snapshots index data keys; do
    f=$(basename "$(find a/r/$t -type f | head -1)")
    [ "$(code -X DELETE "$A/$t/$f")" = 403 ] || bad "DELETE $t"
    [ "$(code -X POST --data-binary x "$A/$t/$f")" = 403 ] || bad "Überschreiben $t"
  done
  [ "$(code -X DELETE "$A/config")" = 403 ] || bad "DELETE config"
  ok "Append-only: Löschen und Überschreiben von snapshots/index/data/keys/config = 403"
  for t in snapshots index data keys; do
    [ "$(code -X POST --data-binary x "$B/$t/$(printf '0%.0s' $(seq 64))")" = 400 ] || bad "falsche Prüfsumme $t"
  done; ok "Empfänger lehnt falsche Prüfsumme in allen vier Verzeichnissen ab (400)"
  # Beschädigung in neuer, noch nicht übertragener Datei
  find a/r/data -type f | sort >vorher; rnd src/zwei.bin 8M; ra backup --pack-size 4 src
  find a/r/data -type f | sort >nachher; comm -13 vorher nachher >neu.txt; new=$(sed -n 1p neu.txt); [ -n "$new" ] || bad "keine neue Datei"
  cp -p "$new" gut; chmod u+w "$new"; printf X | dd of="$new" bs=1 seek=1000 conv=notrunc status=none
  if weiterleitung -src "$A" -dst "$B" >cor.log; then bad "Beschädigung nicht erkannt"; fi
  grep -q 'beschädigt=1' cor.log || bad "nicht gemeldet"
  [ "$(count b/r/snapshots)" = 1 ] || bad "Snapshot trotz Lücke gesendet"
  rb check --no-lock && ok "beschädigte Datei erkannt, nicht gesendet, Snapshot zurückgehalten, Kopie intakt"
  cp gut "$new"; weiterleitung -src "$A" -dst "$B" >cor2.log
  # Reparatur A aus B: neue Datei + rename
  printf X | dd of="$new" bs=1 seek=1000 conv=notrunc status=none
  h=$(basename "$new"); curl -sf "$B/data/$h" -o rep.tmp
  [ "$(sha256sum <rep.tmp | cut -d' ' -f1)" = "$h" ] || bad "Kopie bei B defekt"
  mv rep.tmp "$new"; ra check --read-data && ok "beschädigte Datei auf A aus Kopie von B repariert"
  ;;
faelschung)
  rnd src/eins.bin 4M
  for d in 20 10 3; do ra backup --time "$(date -d "-$d days" '+%F %T')" src; done
  # Angreifer mit Gerätezugang: leere Snapshots, gleicher Host und Pfad
  rm src/eins.bin; : >src/leer
  for t in '+3650 days' '-1 minute' '-1 day' '-8 days' '-15 days'; do ra backup --time "$(date -d "$t" '+%F %T')" src; done
  dry() { ra forget --dry-run --json "$@" | python3 -Ic 'import json,sys
g=json.load(sys.stdin)
r=[s for x in g for s in (x["remove"] or [])]
print(sum(s["summary"]["total_bytes_processed"]>0 for s in r))'; }
  echo "INFO [$G] echte Snapshots gelöscht bei --keep-last 3: $(dry --keep-last 3) von 3"
  echo "INFO [$G] echte Snapshots gelöscht bei --keep-weekly 3: $(dry --keep-weekly 3) von 3"
  echo "INFO [$G] echte Snapshots gelöscht bei --keep-within-weekly 1m: $(dry --keep-within-weekly 1m) von 3"
  [ "$(dry --keep-within 30d)" = 0 ] && ok "--keep-within 30d: kein echter Snapshot gelöscht, trotz Datum in der Zukunft"
  # Zweiter Angriff: Index ohne zugehörige Datenpakete hochladen
  cp -r a/r klon; mkdir -p opfer; rnd opfer/bekannt.bin 6M
  restic -q -r "$W/klon" backup opfer
  for f in klon/index/*; do n=$(basename "$f"); [ -e "a/r/index/$n" ] || [ "$(code -X POST --data-binary @"$f" "$A/index/$n")" = 200 ] || bad "Index-Upload"; done
  orc=0; ra backup --host opfer opfer || orc=$?; echo "INFO [$G] Sicherung des Opfers nach vergiftetem Index: Exit $orc"
  if ra restore latest --host opfer --target opfer-out >rest.log 2>&1 && cmp -s opfer/bekannt.bin opfer-out/opfer/bekannt.bin
  then echo "INFO [$G] Index-Vergiftung: Sicherung des Opfers blieb wiederherstellbar"
  else echo "INFO [$G] Index-Vergiftung WIRKT: Restore des Opfers scheitert"; fi
  if ra check >poison.log 2>&1; then echo "INFO [$G] restic check erkennt es NICHT"; else ok "restic check erkennt die Index-Vergiftung"; fi
  ;;
wartung)
  rnd src/eins.bin 60M; ra backup --pack-size 4 --host pc1 src
  v1=$(du -sm a | cut -f1); ra backup --pack-size 4 --host pc2 src; v2=$(du -sm a | cut -f1)
  weiterleitung -src "$A" -dst "$B" >fwd.log; vb=$(du -sm b | cut -f1)
  [ $((v2-v1)) -le 1 ] && ok "zwei Geräte, gleiche 60 MB: A ${v1} → ${v2} MB, Kopie B ${vb} MB"
  sums src >s1
  # Teilweise ersetzte Daten, damit prune umpackt
  head -c 30M src/eins.bin >src/halb.bin; rm src/eins.bin; ra backup --pack-size 4 --host pc1 src
  weiterleitung -src "$A" -dst "$B" >fwd2.log
  # Rückfallstand per Hardlink, dann Wartung auf A
  mkdir stand; cp -al b/r stand/r
  restic -q -r "rest:$AW/" forget --host pc2 --keep-within 1s --unsafe-allow-remove-all >f.log 2>&1 || true
  ids=$(restic -r "rest:$AW/" snapshots --json | python3 -Ic 'import json,sys;print(*[s["id"] for s in sorted(json.load(sys.stdin),key=lambda s:s["time"])[:-1]])')
  restic -q -r "rest:$AW/" forget $ids --prune --max-unused 0
  ra check && ok "forget/prune über Wartungsinstanz, Append-only-Instanz lief parallel weiter"
  if weiterleitung -src "$A" -dst "$B" -prune >verb.log; then bad "Löschen über Append-only möglich"; fi
  ok "Löschung über Append-only-Zugang beim Partner abgelehnt"
  n=0
  while :; do
    rc=0; weiterleitung -src "$A" -dst "$BW" -prune -fail-after 3 >step.log || rc=$?
    rb check --no-lock >check.log 2>&1 || { cat check.log; bad "check nach Lösch-Schritt $n"; }
    [ $rc = 0 ] && break; [ $rc = 3 ] || { cat step.log; bad "Fehler"; }
    n=$((n+1)); [ $n -lt 40 ] || bad "kein Ende"
  done
  ok "Löschabgleich beim Partner $n-mal abgebrochen: Kopie nach jedem Abbruch fehlerfrei"
  diff <(cd a/r; find data index snapshots -type f | sort) <(cd b/r; find data index snapshots -type f | sort) && ok "A und B danach identisch"
  echo "INFO [$G] B $(du -sm b | cut -f1) MB, zusätzlich durch Rückfallstand $(du -sm b stand | tail -1 | cut -f1) MB"
  restic -q -r "$W/stand/r" --no-cache check --read-data && ok "Rückfallstand (Hardlinks) nach Löschung vollständig lesbar"
  old=$(restic -r "$W/stand/r" --no-cache snapshots --json --host pc2 | python3 -Ic 'import json,sys;print(json.load(sys.stdin)[0]["id"])')
  restic -q -r "$W/stand/r" --no-cache restore "$old" --target out
  [ "$(find out -name eins.bin -exec sha256sum {} + | cut -d' ' -f1)" = "$(cut -d' ' -f1 s1)" ] && ok "gelöschter Snapshot aus Rückfallstand wiederhergestellt"
  ;;
esac
