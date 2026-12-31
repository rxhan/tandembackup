#!/usr/bin/env bash
# Grobe Prüfung des Windows-Installationsprogramms unter Wine: Installation, Dienst, Pipes, Fenster, Update, Entfernen.
# Ersetzt keinen Test unter echtem Windows (VSS, Rechte der Pipes, Benutzerkontensteuerung, Infobereich).
# Aufruf: [BILDER=<ordner>] [NEU=<ordner>] test/windows-wine.sh <Ordner mit tandembackup-agent-setup.exe>. Lädt rund 800 MB.
#   NEU: Pakete einer anderen Version. Prüft, dass sich das offene Symbol nach einem stillen Update selbst neu startet.
#   SIGNIERT=1: stattdessen ein Update aus dem Agent auf das echte, signierte Release 0.1.0-beta.1.
set -uo pipefail
B=${BILDER:-$(mktemp -d)}; N=${NEU:-$(mktemp -d)}; R=$(mktemp -d); [ -z "${SIGNIERT:-}" ] || "$(dirname "$0")/release-holen.sh" "$R" || exit 1
docker run --rm -v "$(realpath "$1"):/p:ro" -v "$(realpath "$B"):/bilder" -v "$(realpath "$N"):/neu:ro" -v "$R:/r" -v "$(realpath "$(dirname "$0")")/fakenode.py:/fakenode.py:ro" -e SIGNIERT="${SIGNIERT:-}" -e MONO_SHA=071f4b2887e1c97a11d791ff3d65be9429eed6dec4c2708888bfd546ba358e23 alpine:3.23 sh -c '
  apk add -q --no-cache wine xvfb xdotool imagemagick font-dejavu >/dev/null 2>&1; export XDG_RUNTIME_DIR=/tmp WINEDEBUG=-all WINEPREFIX=/w DISPLAY=:9
  Xvfb :9 -screen 0 1280x1024x24 >/dev/null 2>&1 &
  O="/w/drive_c/Program Files/TandemBackup"; A="$O/tandembackup-agent.exe"; G="$O/TandemBackup.exe"; Z=/w/drive_c/ProgramData/TandemBackup/agent.json; f=0
  p() { t=$1; shift; if "$@" >/tmp/o 2>&1; then echo "OK   $t"; else echo "FAIL $t"; tail -n 5 /tmp/o; f=1; fi; }
  agent() { timeout 20 wine "$A" "$@" 2>&1; }
  # Wine verbindet den ersten Client nach dem Start mit der Platzhalter-Instanz der Pipe, die
  # Windows für Verbindungen sperrt. Er bekommt nie eine Antwort und wird hier geopfert.
  erster() { sleep 1; timeout 4 wine "$A" "$1" >/dev/null 2>&1; }
  laeuft() { erster status; for i in 1 2 3 4 5 6 7 8 9 10; do agent status | grep -q "\"eingerichtet\":false" && return; sleep 1; done; agent status; return 1; }
  kennung() { grep -o "sign_key[^,]*" $Z; }
  fenster() { for i in $(seq 40); do n=$(xdotool search --name "^TandemBackup$" 2>/dev/null | tail -1); [ -n "$n" ] && return; sleep 1; done; return 1; }
  nein() { ! "$@"; }
  sagt() { m=$1; shift; "$@" 2>&1 | tee /dev/stderr | grep -q "$m"; }
  if [ "$SIGNIERT" ]; then # vor dem ersten Start, Wine übernimmt die Zertifikate des Systems
    apk add -q --no-cache python3 openssl ca-certificates >/dev/null 2>&1; echo "127.0.0.1 node.example.com" >>/etc/hosts
    openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj /CN=node.example.com -addext subjectAltName=DNS:node.example.com -keyout /k.pem -out /usr/local/share/ca-certificates/t.crt 2>/dev/null; update-ca-certificates >/dev/null 2>&1
    python3 /fakenode.py /r /usr/local/share/ca-certificates/t.crt /k.pem 0.1.0-beta.1 >/dev/null 2>&1 &
  fi
  WINEDLLOVERRIDES="mscoree=,mshtml=" timeout 120 wineboot -i >/dev/null 2>&1; wineserver -w # ohne Rückfrage nach Mono; erst nach dem ersten Start sind Dienste möglich
  wget -qO /m.msi https://dl.winehq.org/wine/wine-mono/10.4.1/wine-mono-10.4.1-x86.msi && echo "$MONO_SHA  /m.msi" | sha256sum -c - >/dev/null || { echo "FAIL Wine Mono laden"; exit 1; }
  wine msiexec /i /m.msi /qn >/dev/null 2>&1; rm /m.msi # ersetzt hier das .NET Framework von Windows
  p "Installation" wine /p/tandembackup-agent-setup.exe /S
  p "Programme sind da" test -s "$A" -a -s "$O/restic.exe" -a -s "$G"
  p "restic startet" sh -c "wine \"$O/restic.exe\" version | grep 0.20.0"
  p "Startmenü-Eintrag" sh -c "find /w/drive_c -name TandemBackup.lnk | grep ."
  p "Symbol startet mit der Anmeldung" sh -c "wine reg query \"HKLM\\Software\\Microsoft\\Windows\\CurrentVersion\\Run\" /v TandemBackup /reg:64 | grep TandemBackup.exe"
  p "Dienst antwortet über die Pipe für alle" laeuft
  erster zustand
  p "Dienst antwortet über die Pipe für Administratoren" sh -c "timeout 20 wine \"$A\" zustand | grep einrichten"
  if [ "$SIGNIERT" ]; then
    wine explorer /desktop=offen,300x200 >/dev/null 2>&1 & # ohne offenes Programm beendet sich Wine samt Dienst
    agent koppeln node.example.com:8443 AAAAA-AAAAA >/dev/null; K=$(kennung); D=/r/tandembackup-agent-setup.exe
    angebot() { for i in $(seq 25); do agent update --pruefen | grep "0.1.0-beta.1" && return; sleep 2; done; agent zustand; return 1; }
    p "Agent zeigt die neue Version an" angebot
    cp $D /tmp/echt; printf x >>$D; p "manipuliertes Paket abgelehnt" sagt "Herkunftsnachweis" agent update; cp /tmp/echt $D
    p "nichts installiert" [ "$(agent version | tr -d "\r")" = dev ]
    # Nicht „update“: Der Installer von Beta 1 kann ein laufendes agent.exe noch nicht ersetzen, neuere benennen es um.
    agent api POST /api/update; for i in $(seq 40); do [ "$(agent version | tr -d "\r")" = 0.1.0-beta.1 ] && break; sleep 1; done
    p "echtes Paket installiert" [ "$(agent version | tr -d "\r")" = 0.1.0-beta.1 ]
    # Beta 1 gibt auf, solange ein alter Aufruf die Pipe hält. Windows startet den Dienst dann nach einer Minute neu.
    neu() { for i in $(seq 12); do erster status; agent status | grep "\"version\":\"0.1.0-beta.1\"" && return; sleep 5; done; wine sc query TandemBackupAgent; return 1; }
    p "Dienst läuft in der neuen Version" neu
    p "Zustand unverändert" [ -n "$K" -a "$K" = "$(kennung)" ]
    exit $f
  fi
  p "Kein Port offen" sh -c "! netstat -tln | grep 8484"
  p "Zustand liegt in ProgramData" test -s $Z
  K=$(kennung); [ -n "$K" ] || { echo "FAIL Kennung leer"; f=1; }
  wine "$G" --einstellungen >/dev/null 2>&1 &
  p "Fenster öffnet sich" fenster; sleep 6; import -window root /bilder/wine-fenster.png
  wine "$G" >/tmp/symbol 2>&1 & s=$!; sleep 6; p "Symbol läuft" kill -0 $s
  p "Update bei laufendem Dienst und offenem Fenster" wine /p/tandembackup-agent-setup.exe /S
  p "Dienst läuft nach dem Update" laeuft
  p "Zustand unverändert" [ "$K" = "$(kennung)" ]
  if [ -e /neu/tandembackup-agent-setup.exe ]; then
    pgrep TandemBackup >/tmp/vorher; p "Symbol übersteht das stille Update" test -s /tmp/vorher
    wine "$A" >/dev/null 2>&1 & # dazu ein laufendes agent.exe
    p "Update auf andere Version" wine /neu/tandembackup-agent-setup.exe /S; laeuft >/dev/null
    p "alle Programme ersetzt" [ "$(agent version | tr -d "\r")" = 9.9.9 ]
    neustart() { for i in $(seq 50); do n=$(pgrep TandemBackup | grep -vxFf /tmp/vorher | wc -l); [ "$n" -ge 2 ] && ! pgrep TandemBackup | grep -xFf /tmp/vorher && return; sleep 2; done; ps -o pid,args; return 1; }
    p "Symbol und Fenster starten sich in der neuen Version neu" neustart
  fi
  p "Entfernen" wine "$O/deinstallieren.exe" /S; sleep 4
  weg() { for i in $(seq 15); do [ ! -e "$O" ] && ! wine sc query TandemBackupAgent && return; sleep 1; done; ls "$O"; ps -o pid,args | grep "[a]ndem"; return 1; }
  p "Programme und Dienst weg" weg
  p "Passwortordner bleibt" test -s $Z
  exit $f'
