# TandemBackup

*[English version](README.en.md)*

Zwei Haushalte sichern ihre Geräte zu Hause und bewahren gegenseitig eine verschlüsselte Kopie auf. Brennt es bei einem, liegt beim anderen noch alles. Lesen kann der andere nichts davon. Der jeweils andere Haushalt heißt hier Tandempartner, kurz Partner.

> **Beta.** Automatisch getestet mit zwei Nodes in Containern. Auf echten Geräten liefen bisher zwei Nodes mit Debian 13 (amd64) im selben Heimnetz und die Sicherung eines Windows-Rechners. Raspberry Pi, Proxmox VE, Android und zwei getrennte Standorte sind noch nicht erprobt, siehe [Manuelle Tests](docs/MANUELLE-TESTS.md). Bitte noch nicht als einzige Sicherung nutzen.

![Übersicht mit Geräten, Datenverkehr und Speicherplatz](docs/bilder/uebersicht.png)
*Beispieldaten*

## So funktioniert es

1. Jedes Gerät verschlüsselt selbst und sichert auf den eigenen Node, einen kleinen Rechner zu Hause.
2. Der Node überträgt neue Daten durch einen WireGuard-Tunnel zum Node des Partners.
3. Das Passwort gibt es nur auf den Geräten und auf dem ausgedruckten Notfallblatt. Kein Node kennt es.

Gespeichert wird im Format von [restic](https://restic.net). Im Notfall genügen eine der beiden Platten, das Notfallblatt und das normale Programm `restic`. Diese Software ist dafür nicht nötig.

## Das brauchst du

- Je Haushalt einen Raspberry Pi 4/5 (64 Bit) oder einen Rechner mit Debian 13, dazu Docker und eine Festplatte oder SSD mit ext4
- Öffentliches IPv6 an beiden Anschlüssen; an mindestens einem lässt sich ein UDP-Port freigeben
- Je Haushalt eine Domain bei IONOS

## Schnellstart

```sh
curl -fsSL https://github.com/rxhan/tandembackup/releases/download/v0.1.0-beta.7/tandembackup-node.tar.gz | tar xz
sudo tandembackup/install.sh /mnt/backup
```

Das Skript prüft die Voraussetzungen, startet den Node und zeigt Adresse und Einmalcode an. Alles Weitere erklärt der Assistent im Browser. Ausführlich: [Handbuch](docs/HANDBUCH.md).

| Assistent | Handy, dunkel |
|---|---|
| ![Assistent, Schritt Domain](docs/bilder/assistent.png) | ![Übersicht auf dem Handy](docs/bilder/handy.png) |

Unter Windows sitzt TandemBackup als Symbol im Infobereich. Das Fenster öffnet sich erst nach der Abfrage von Windows:

| Übersicht | Dateien wiederherstellen |
|---|---|
| ![Windows-Programm, Übersicht](docs/bilder/windows-uebersicht.png) | ![Windows-Programm, Wiederherstellen](docs/bilder/windows-wiederherstellen.png) |

*Beispieldaten, aufgenommen unter Wine. Unter Windows 10 und 11 sehen Rahmen und Schrift etwas anders aus.*

## Ehrliche Grenzen

- **Ohne Passwort ist alles verloren.** Niemand kann es zurücksetzen.
- Geräte in einem gemeinsamen Repository können die Daten der anderen Geräte im Haushalt lesen. Wer das nicht will, wählt „Eigenes Repository“.
- Ein kompromittiertes Verwaltungsgerät kann eine falsche Löschliste signieren. Beide Nodes behalten deshalb vor jedem Aufräumen einen Rückfallstand, üblich sind 14 Tage.
- Sichern zwei Geräte gleichzeitig dieselben neuen Daten, liegen sie bis zum nächsten Aufräumen doppelt auf der Platte.
- Proxmox VE: Ohne Proxmox Backup Server wird jede VM bei jeder Sicherung ganz gelesen.
- Android: Ohne Root fehlen App-interne Daten wie Chatverläufe.
- Nur IONOS als DNS-Anbieter, nur zwei Standorte, kein macOS-Agent.
- Die Installationsprogramme sind nicht mit einem Windows-Zertifikat signiert. Windows warnt deshalb beim Start.

## Speicherbedarf des Nodes

Im Integrationstest auf einem amd64-Rechner belegten die Programme beider Container zusammen rund 30 MB, in der Spitze mit Dateicache rund 130 MB. Messwerte vom Raspberry Pi fehlen noch.

## Datenschutz

Keine Telemetrie. Der Node fragt einmal am Tag bei GitHub nach einer neuen Version. Das lässt sich in den Einstellungen abschalten.

## Mehr

[Handbuch](docs/HANDBUCH.md) · [Architektur](docs/ARCHITEKTUR.md) · [Manuelle Tests](docs/MANUELLE-TESTS.md) · [Sicherheit](SECURITY.md) · [Mitmachen](CONTRIBUTING.md) · [Änderungen](CHANGELOG.md)

Lizenz: [Apache-2.0](LICENSE). Images und Pakete enthalten eigenständige Programme unter eigenen Lizenzen, darunter restic und rest-server (BSD-2-Clause), acme.sh (GPL-3.0), wireguard-tools, nftables und iproute2 (GPL-2.0).
