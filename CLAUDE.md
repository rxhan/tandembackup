# TandemBackup

Repository auf GitHub: `rxhan/tandembackup` (Push nur nach Freigabe; `main` nimmt nur Änderungen mit grüner CI an).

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
- `cmd/netz`: Container mit `NET_ADMIN`. Verwaltet nur `tb0` und die Tabelle `inet tandembackup`.
- `cmd/node`: Container ohne Rechte. Web, DNS-Abgleich, DynDNS, Zertifikate, Diagnose.
- `internal/netzapi`: einzige Schnittstelle zwischen beiden (Unix-Socket), bewusst klein halten.
- Beide laufen im Host-Netz. Nie `ports:` in `compose.yaml` verwenden.
- `internal/herkunft`: prüft Agent-Updates (Sigstore). Name und Tag-Schema von `.github/workflows/release.yml` stehen dort fest, beides nur zusammen ändern. Der Agent vertraut dem Node bei Updates nicht.
- `internal/vma`: sortiert den Strom von `vzdump`. Das Ergebnis muss eine gültige VMA bleiben, nach jeder Änderung `test/vma.sh` ausführen.
- Neue Einstellungen: `internal/config` samt Test, `compose.yaml`, `.env.example`.

## Befehle
    go vet ./... && go test ./...
    docker build --target netz -t tandembackup-netz:dev . && docker build --target node -t tandembackup-node:dev . && docker build --target agent -t tandembackup-agent:dev .
    docker build --target gui -t tandembackup-gui:dev .
    for t in fakes werkzeug geraet browser fenster; do docker build -f test/integration/Dockerfile --target $t -t tandembackup-$t:dev .; done
    bash test/integration/lauf.sh [sperre|stoerung|standard|sicherung|schutz|platte|wartung|oberflaeche|proxmox|update|umzug]   # ohne Angabe: alle, rund 14 min
    BILDER=<ordner> bash test/integration/lauf.sh oberflaeche   # legt Bildschirmfotos ab
    test/integration/alt.sh <Tag oder Commit>   # Images der Vorversion für die Gruppe update
    docker build --target pakete --build-arg VERSION=0.1.0 -o ausgabe . && test/pakete.sh ausgabe && test/windows-wine.sh ausgabe
    test/install.sh; test/versionen.sh
    test/vma.sh <Agent-Programm>   # VM-Sicherung mit dem echten „vma“ von Proxmox
    test/agent-update.sh ausgabe; SIGNIERT=1 test/windows-wine.sh ausgabe   # Update auf das echte Release, ausgabe mit VERSION=dev bauen
    go run ./internal/herkunft/wurzel   # Schlüssel von Sigstore vor einem Release erneuern

## Oberfläche
- `web/quelle`: `node.tsx` (Node), `gemein.tsx`, `diagramm.tsx`. Der Docker-Build erzeugt `web/dist`.
- Deutscher Text ist der Schlüssel, `en.json` die Übersetzung, auch für Meldungen des Servers. `node pruefe.mjs` muss fehlerfrei sein (`--liste` zeigt fehlende).
- Pfade und Dateinamen nur am Gerät (Agent).
- Windows: `pakete/windows/gui` (C#, Windows Forms, nur Bordmittel des .NET Framework 4). Das Symbol im Infobereich läuft ohne Administratorrechte und kennt nur `/api/status` und „Jetzt sichern“, alles andere läuft im Fenster mit Administratorrechten. Zugriffsschutz: zwei Named Pipes in `internal/agent/system_windows.go`.
- Der Agent öffnet auf keinem System einen Port. Linux und Proxmox: keine Oberfläche, alles über `cmd/agent/cli.go`. Jede neue Funktion des Agents braucht dort einen Befehl.

## Prototyp (Phase 0)
Braucht `restic` 0.20.0, `rest-server` 0.15.0 und das gebaute Programm im `PATH`.

    docker run --rm --network none -v "$PWD/prototype/weiterleitung":/src:ro -v <bin>:/out \
      -e CGO_ENABLED=0 -w /src golang:1.26-alpine go build -o /out/weiterleitung .
    prototype/weiterleitung/alle.sh
