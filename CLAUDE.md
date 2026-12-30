# BruderBackup

Architektur und offene Entscheidungen: `docs/ARCHITEKTUR.md`.

## Regeln
- Der Node besitzt nie Repository-Passwörter, Pfade oder Dateinamen, auch nicht in Logs.
- Keine eigene Kryptografie, kein eigenes Backup-Format. Jede Kopie bleibt mit normalem `restic` lesbar.
- Weiterleitung: auflisten `snapshots → index → data → keys`, senden `keys → data → index → snapshots`, löschen `snapshots → index → data`.
- Aufbewahrung nur mit `--keep-within`.
- Keine echten Domains, Adressen oder Namen im Repository: `example.com`, `2001:db8::/32`.
- Kein Zugriff auf echte Firewall, echtes DNS oder echte Datenträger ohne Freigabe. Kein Push ohne Freigabe.
- Nichts als funktionierend beschreiben, was nicht ausgeführt wurde.

## Prototyp (Phase 0)
Braucht `restic` 0.20.0, `rest-server` 0.15.0 und das gebaute Programm im `PATH`.

    docker run --rm --network none -v "$PWD/prototype/weiterleitung":/src:ro -v <bin>:/out \
      -e CGO_ENABLED=0 -w /src golang:1.26-alpine go build -o /out/weiterleitung .
    prototype/weiterleitung/alle.sh
