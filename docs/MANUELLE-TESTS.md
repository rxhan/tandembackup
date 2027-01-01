# Manuelle Tests

Was sich hier nicht automatisch prüfen lässt. Bitte Ergebnis und Datum eintragen.

## Phase 1

| Nr. | Was | Ergebnis |
|---|---|---|
| M1 | Start mit `compose.yaml` im echten Host-Netz | teilweise, 30.12.2026: zwei Nodes mit Debian 13 (amd64) laufen. Vergleich der Firewall-Regeln (Schritt 4) offen |
| M2 | Raspberry Pi 4/5 (arm64) als Node | offen |
| M3 | IONOS mit echtem Konto | teilweise, 30.12.2026: AAAA-Einträge und echte Zertifikate. Vergleich der übrigen Einträge (Schritt 3) offen |
| M4 | Portfreigabe im Router | offen, beide Nodes stehen noch im selben Heimnetz |
| M5 | Nächtliche Zwangstrennung | teilweise, 01.01.2027: neues IPv6-Präfix über Nacht, DNS und Tunnel stimmten danach von selbst. Mit zwei getrennten Anschlüssen offen |

### M1/M2 – Start auf echter Hardware
Verändert den Host: legt die Schnittstelle `tb0` und die Tabelle `inet tandembackup` an.

1. Vorher sichern: `sudo nft list ruleset > vorher.txt`
2. `.env` ausfüllen, `docker compose -f compose.yaml -f compose.dev.yaml up -d --build` (nach dem ersten Release genügt `install.sh`)
3. `docker compose ps` zeigt beide Container als `healthy`.
4. `sudo nft list ruleset > nachher.txt; diff vorher.txt nachher.txt`: Außer Zählerständen kommt nur die Tabelle `inet tandembackup` hinzu.
5. `docker compose exec node node diagnose`: Bei der eigenen Adresse darf keine Warnung zu Privacy-Adressen stehen.
6. Speicherbedarf notieren: `docker stats --no-stream`
7. Pi: Strom trennen, wieder verbinden, nach 5 Minuten Schritt 5 wiederholen.

### M3 – IONOS
1. Vorhandene Einträge der Domain im IONOS-Kundencenter notieren.
2. Domain, Adresse und API-Key eintragen, zwei Minuten warten.
3. Im IONOS-Kundencenter prüfen: Der AAAA-Eintrag stimmt, alle anderen Einträge sind unverändert.
4. `TB_ACME_SERVER=letsencrypt_test`. Nach einigen Minuten meldet die Diagnose ein Zertifikat.
5. Erst danach auf `letsencrypt` umstellen. Der Node holt dann von selbst ein neues Zertifikat.

### M4 – Portfreigabe (FRITZ!Box)
1. Internet > Freigaben > Portfreigaben > Gerät für Freigaben hinzufügen, den Node wählen.
2. Neue Freigabe: Protokoll UDP, Port aus `TB_WG_PORT`, Internetzugriff über IPv6.
3. Beim Partner `docker compose exec node node diagnose`: „Tunnel zum Partner“ steht auf OK.
4. Testweise beim Partner die Freigabe löschen und dessen Router neu starten: Der Tunnel muss trotzdem wieder entstehen.

### M5 – Zwangstrennung
Beide Router gleichzeitig neu verbinden. Nach höchstens 5 Minuten steht der Tunnel wieder.

## Phase 2 bis 5

| Nr. | Was | Automatisch geprüft ist bereits | Ergebnis |
|---|---|---|---|
| M6 | Windows 10 und 11 | Installation, Dienst, Pipes, Update, Entfernen unter Wine, Bedienung des Fensters unter Mono | teilweise, 31.12.2026: Einrichtung, tägliche Sicherung, Update aus dem Agent auf einem echten Rechner. Schritte 2, 4, 5 und 6 offen |
| M7 | Proxmox VE | Ablauf mit nachgebauten Werkzeugen, sortierter Datenstrom mit dem echten `vma` | teilweise, 31.12.2026: VM gesichert (14 GB gelesen, zweiter Lauf 7 MB neu), aus der Kopie beim Partner unter neuer ID wiederhergestellt und gestartet. Container und Schritt 2 offen |
| M8 | Android mit ResticDroid | normales `restic` mit den angezeigten Zugangsdaten | offen |
| M9 | Linux-Paket mit systemd | Installation in Debian 13, Update aus dem Agent mit systemd im Container | teilweise, 01.01.2027: Dienst, Zeitplan und Update aus dem Agent auf einem echten Gerät. Neustart und Entfernen offen |
| M10 | Installation auf frischem Debian 13 und auf dem Raspberry Pi | `install.sh` mit nachgebautem Docker | offen |
| M11 | Dauer und Speicherbedarf auf dem Raspberry Pi 4 | – | offen |
| M12 | Notfallblatt drucken und QR-Code der Einladung fotografieren | Anzeige im Browser | offen |
| M13 | Stromausfall | Abbruch der Weiterleitung an beliebiger Stelle | offen |
| M14 | Gotify mit echtem Server | Versand an einen nachgebauten Server | erledigt, 01.01.2027: Testnachricht angekommen |
| M15 | Umzug eines Nodes auf ein neues Gerät | alle Schritte mit leerem Datenträger, verlorenem Schlüssel und verlorenem `eigene` (Gruppe `umzug`) | offen |
| M16 | Wiederherstellen nur mit Notfallblatt und Datenträger | normales `restic` mit der Platte des Partners | offen |

### M6 – Windows
1. `tandembackup-agent-setup.exe` ausführen. Die Warnung von SmartScreen ist erwartet.
2. „Jetzt einrichten?“ mit Ja beantworten, das Fenster öffnet sich. Im Task-Manager > Details, Spalte „Erhöht“: `TandemBackup.exe` läuft zweimal, das Fenster mit „Ja“, das Symbol im Infobereich mit „Nein“.
   - Symbol doppelt anklicken: Windows fragt nach Administratorrechten. Mit „Nein“ öffnet sich nichts.
   - In einer normalen Eingabeaufforderung: `"C:\Program Files\TandemBackup\tandembackup-agent.exe" zustand` muss abgelehnt werden, `status` antwortet sofort.
   - Nach Ab- und Anmelden ist das Symbol wieder da. „Jetzt sichern“ dort startet eine Sicherung ohne Rechteabfrage.
   - Notfallblatt ansehen und drucken: alles auf einer Seite, QR-Code lesbar.
3. Koppeln, Notfallblatt drucken, Ordner „Dokumente“ sichern. Dabei eine Word-Datei geöffnet lassen. Sie muss in der Sicherung sein (VSS).
4. Zeitplan auf eine Zeit legen, zu der der Rechner aus ist. Nach dem Einschalten wird die Sicherung nachgeholt. Danach beim Plan den Haken „Nachholen …“ entfernen und wiederholen: Die Sicherung läuft erst zur nächsten geplanten Zeit.
5. Als normaler Benutzer `C:\ProgramData\TandemBackup` öffnen: Der Zugriff muss verweigert werden.
6. Eine Datei in einen leeren Ordner wiederherstellen und vergleichen.
7. Installationsprogramm erneut ausführen: Einstellungen bleiben, Dienst läuft.
   - Sobald der Node eine neuere Version hat: „Jetzt aktualisieren“ klicken. Fenster und Symbol erscheinen in der neuen Version wieder, das Symbol ohne Administratorrechte („Erhöht“: Nein).
8. Neustart, Ruhezustand: Dienst läuft danach weiter.

### M7 – Proxmox VE
Nur mit einer unwichtigen VM beginnen.
1. Paket installieren, koppeln, Plan für eine laufende VM und einen Container anlegen, sichern.
2. Während der Sicherung in der VM arbeiten: Sie bleibt benutzbar.
3. Beide unter neuer ID wiederherstellen. Netzwerk der neuen VM vor dem Start trennen, dann starten und Dateien prüfen.
4. Zweite Sicherung ohne Änderungen: „Neu gespeichert“ muss klein sein.

### M8 – Android
[Handbuch, Abschnitt Android](HANDBUCH.md#android) Schritt für Schritt ausführen. Stimmen die Bezeichnungen in der App? Danach ein Foto über **Snapshots** wiederherstellen. Bitte Bildschirmfotos für das Handbuch mitschicken, ohne private Inhalte.

### M9 – Linux mit systemd
`sudo apt install ./tandembackup-agent_*.deb`, `sudo tandembackup-agent einrichten`, `systemctl status tandembackup-agent`, Neustart, erneut prüfen, `sudo apt remove tandembackup-agent`. `/var/lib/tandembackup-agent` bleibt bestehen.

### M10/M11 – Raspberry Pi
Schnellstart aus der README. Bis zum Assistenten höchstens drei Befehle. Während einer großen Sicherung `docker stats --no-stream` und die Temperatur in der Übersicht notieren.

### M15 – Umzug auf ein neues Gerät
Am besten, solange beide Nodes im selben Heimnetz stehen. Den alten Node und seine Platte aufheben, bis alles geprüft ist.

1. [Handbuch, Abschnitt „Umzug auf ein neues Gerät“](HANDBUCH.md#umzug-auf-ein-neues-gerät) Schritt für Schritt ausführen. Stimmt jeder Befehl, auch mit dem echten `docker compose`?
2. Auf dem neuen Node `docker compose exec node node diagnose`: Tunnel, Datenträger und DNS-Eintrag stehen auf OK. Die Geräte melden sich ohne Änderung.
3. Auf dem neuen Node ein Gerät sichern. Der Stand kommt beim Partner an.
4. Bei leerem Datenträger: Dauer der neuen Übertragung notieren. Danach auf beiden Nodes die Dateien zählen, `eigene` hier und `gast` dort müssen gleich viele haben: `sudo find /mnt/backup/tandembackup/eigene -type f -not -path '*/locks/*' | wc -l`
5. Auf beiden Seiten im Verwaltungsgerät „Test-Wiederherstellung“ starten.
6. Auf einem Raspberry Pi zugleich M2 und M11 ausführen: Strom trennen, Speicherbedarf und Temperatur notieren.

**Zurück zum alten Node:** neuen mit `docker compose stop` anhalten, erst dann den alten starten. Sicherungen, die nur der neue Node hat, fehlen ihm.

### M16 – Nur mit dem Notfallblatt
Auf einem Rechner ohne TandemBackup das normale `restic` installieren, den Datenträger **des Partners** anschließen und nur lesend einhängen. Mit den Befehlen vom ausgedruckten Notfallblatt eine Datei wiederherstellen und vergleichen.

### M13 – Stromausfall
Während einer Sicherung und während der Weiterleitung den Node vom Strom trennen. Nach dem Start: „Alle Prüfsummen jetzt prüfen“ und im Verwaltungsgerät „Repository prüfen“ melden keine Fehler.
