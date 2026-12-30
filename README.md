# BruderBackup

Zwei Haushalte sichern ihre Geräte und bewahren gegenseitig eine verschlüsselte Kopie auf.

> **In Entwicklung. Noch keine Sicherungen möglich.** Fertig ist die Verbindung zwischen zwei Nodes (Phase 1).

*English: Two households back up their devices and keep an encrypted copy for each other. Work in progress, backups are not possible yet. Full English documentation follows before the first release.*

## Ausprobieren

Voraussetzungen: Raspberry Pi 4/5 (64 Bit) oder Debian 13, Docker, öffentliches IPv6, eine Domain bei IONOS.

    cp .env.example .env      # ausfüllen
    docker compose up -d --build
    docker compose exec node node diagnose

Schlüssel austauschen: Jeder zeigt seinen öffentlichen Schlüssel mit `docker compose exec netz netz schluessel` an. Einer erzeugt mit `docker compose exec netz netz psk` den gemeinsamen Schlüssel. Beide tragen die Werte in `.env` ein und starten neu.

Entfernen: `docker compose stop && docker compose run --rm netz aufraeumen && docker compose down`. Ohne `aufraeumen` bleibt die Firewall-Tabelle `inet bruderbackup` absichtlich bis zum Neustart des Hosts bestehen.

## Grenzen

- Mindestens ein Standort muss per IPv6 von außen erreichbar sein.
- Eine vorhandene Host-Firewall wird nicht verändert. Sperrt sie den WireGuard-Port, muss er dort freigegeben werden.
- Umgesetzt ist nur IONOS als DNS-Anbieter.

Mehr: [Architektur](docs/ARCHITEKTUR.md) · [Manuelle Tests](docs/MANUELLE-TESTS.md) · [Sicherheit](SECURITY.md) · [Mitmachen](CONTRIBUTING.md)

Lizenz: [Apache-2.0](LICENSE). Die Images enthalten eigenständige Programme unter eigenen Lizenzen, darunter acme.sh (GPL-3.0), wireguard-tools, nftables und iproute2 (GPL-2.0).
