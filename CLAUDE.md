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

## Aufbau
- `cmd/netz`: Container mit `NET_ADMIN`. Verwaltet nur `bb0` und die Tabelle `inet bruderbackup`.
- `cmd/node`: Container ohne Rechte. Web, DNS-Abgleich, DynDNS, Zertifikate, Diagnose.
- `internal/netzapi`: einzige Schnittstelle zwischen beiden (Unix-Socket), bewusst klein halten.
- Beide laufen im Host-Netz. Nie `ports:` in `compose.yaml` verwenden.
- Neue Einstellungen: `internal/config` samt Test, `compose.yaml`, `.env.example`.

## Befehle
    go vet ./... && go test ./...
    docker build --target netz -t bruderbackup-netz:dev . && docker build --target node -t bruderbackup-node:dev .
    docker build -f test/integration/Dockerfile --target fakes -t bruderbackup-fakes:dev .
    docker build -f test/integration/Dockerfile --target werkzeug -t bruderbackup-werkzeug:dev .
    bash test/integration/lauf.sh [sperre|stoerung|standard]   # ohne Angabe: alle parallel, rund 3,5 min

## Prototyp (Phase 0)
Braucht `restic` 0.20.0, `rest-server` 0.15.0 und das gebaute Programm im `PATH`.

    docker run --rm --network none -v "$PWD/prototype/weiterleitung":/src:ro -v <bin>:/out \
      -e CGO_ENABLED=0 -w /src golang:1.26-alpine go build -o /out/weiterleitung .
    prototype/weiterleitung/alle.sh
