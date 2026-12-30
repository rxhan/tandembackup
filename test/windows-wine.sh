#!/usr/bin/env bash
# Grobe Prüfung des Windows-Installationsprogramms unter Wine: Installation, Dienst, Pipes, Fenster, Update, Entfernen.
# Ersetzt keinen Test unter echtem Windows (VSS, Rechte der Pipes, Benutzerkontensteuerung, Infobereich).
# Aufruf: [BILDER=<ordner>] test/windows-wine.sh <Ordner mit tandembackup-agent-setup.exe>. Lädt rund 800 MB.
set -uo pipefail
B=${BILDER:-$(mktemp -d)}
docker run --rm -v "$(realpath "$1"):/p:ro" -v "$(realpath "$B"):/bilder" -e MONO_SHA=071f4b2887e1c97a11d791ff3d65be9429eed6dec4c2708888bfd546ba358e23 alpine:3.23 sh -c '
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
  p "Kein Port offen" sh -c "! netstat -tln | grep 8484"
  p "Zustand liegt in ProgramData" test -s $Z
  K=$(kennung); [ -n "$K" ] || { echo "FAIL Kennung leer"; f=1; }
  wine "$G" --einstellungen >/dev/null 2>&1 &
  p "Fenster öffnet sich" fenster; sleep 6; import -window root /bilder/wine-fenster.png
  wine "$G" >/tmp/symbol 2>&1 & s=$!; sleep 6; p "Symbol läuft" kill -0 $s
  p "Update bei laufendem Dienst und offenem Fenster" wine /p/tandembackup-agent-setup.exe /S
  p "Dienst läuft nach dem Update" laeuft
  p "Zustand unverändert" [ "$K" = "$(kennung)" ]
  p "Entfernen" wine "$O/deinstallieren.exe" /S; sleep 4
  p "Programme und Dienst weg" sh -c "[ ! -e \"$A\" ] && [ ! -e \"$G\" ] && ! wine sc query TandemBackupAgent"
  p "Passwortordner bleibt" test -s $Z
  exit $f'
