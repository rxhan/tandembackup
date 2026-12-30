#!/usr/bin/env bash
# Grobe Prüfung des Windows-Installationsprogramms unter Wine: Installation, Dienst, Update, Entfernen.
# Ersetzt keinen Test unter echtem Windows (VSS, Rechte, Benutzerkontensteuerung).
# Aufruf: test/windows-wine.sh <Ordner mit tandembackup-agent-setup.exe>. Lädt rund 700 MB.
set -uo pipefail
docker run --rm -v "$(realpath "$1"):/p:ro" alpine:3.23 sh -c '
  apk add -q --no-cache wine curl >/dev/null 2>&1; export XDG_RUNTIME_DIR=/tmp WINEDEBUG=-all WINEPREFIX=/w DISPLAY=
  A="/w/drive_c/Program Files/TandemBackup/tandembackup-agent.exe"; f=0
  p() { t=$1; shift; if "$@" >/tmp/o 2>&1; then echo "OK   $t"; else echo "FAIL $t"; tail -n 5 /tmp/o; f=1; fi; }
  laeuft() { for i in 1 2 3 4 5 6 7 8 9 10; do curl -sf -o /dev/null http://127.0.0.1:8484/ && return; sleep 1; done; return 1; }
  aus() { ! curl -s -o /dev/null http://127.0.0.1:8484/; }
  wineboot -i >/dev/null 2>&1; wineserver -w # erst nach dem ersten Start sind Dienste möglich
  p "Installation" wine /p/tandembackup-agent-setup.exe /S; wineserver -w & sleep 1
  p "Programm und restic sind da" test -s "$A" -a -s "${A%/*}/restic.exe"
  p "restic startet" sh -c "wine \"${A%/*}/restic.exe\" version | grep 0.20.0"
  p "Startmenü-Eintrag" sh -c "find /w/drive_c -name TandemBackup.lnk | grep ."
  p "Dienst läuft, Oberfläche antwortet" laeuft
  p "Zustand liegt in ProgramData" test -s /w/drive_c/ProgramData/TandemBackup/agent.json
  K=$(grep -o "ui_token[^,]*" /w/drive_c/ProgramData/TandemBackup/agent.json)
  p "Update über den laufenden Dienst" wine /p/tandembackup-agent-setup.exe /S
  p "Dienst läuft nach dem Update" laeuft
  p "Zustand unverändert" [ "$K" = "$(grep -o "ui_token[^,]*" /w/drive_c/ProgramData/TandemBackup/agent.json)" ]
  p "Entfernen" wine "${A%/*}/deinstallieren.exe" /S; sleep 4
  p "Programm und Dienst weg" sh -c "[ ! -e \"$A\" ]"; p "Oberfläche aus" aus
  p "Passwortordner bleibt" test -s /w/drive_c/ProgramData/TandemBackup/agent.json
  exit $f'
