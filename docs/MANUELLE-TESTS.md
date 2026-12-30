# Manuelle Tests

Was sich hier nicht automatisch prüfen lässt. Bitte Ergebnis und Datum eintragen.

## Phase 1

| Nr. | Was | Ergebnis |
|---|---|---|
| M1 | Start mit `compose.yaml` im echten Host-Netz | offen |
| M2 | Raspberry Pi 4/5 (arm64) | offen |
| M3 | IONOS mit echtem Konto | offen |
| M4 | Portfreigabe im Router | offen |
| M5 | Nächtliche Zwangstrennung | offen |

### M1/M2 – Start auf echter Hardware
Verändert den Host: legt die Schnittstelle `bb0` und die Tabelle `inet bruderbackup` an.

1. Vorher sichern: `sudo nft list ruleset > vorher.txt`
2. `.env` ausfüllen, `docker compose up -d --build`
3. `docker compose ps` zeigt beide Container als `healthy`.
4. `sudo nft list ruleset > nachher.txt; diff vorher.txt nachher.txt`: Außer Zählerständen kommt nur die Tabelle `inet bruderbackup` hinzu.
5. `docker compose exec node node diagnose`: Bei der eigenen Adresse darf keine Warnung zu Privacy-Adressen stehen.
6. Speicherbedarf notieren: `docker stats --no-stream`
7. Pi: Strom trennen, wieder verbinden, nach 5 Minuten Schritt 5 wiederholen.

### M3 – IONOS
1. Vorhandenen A-Eintrag des Hostnamens notieren, falls es einen gibt.
2. `BB_DYNDNS_URL` eintragen, starten, zwei Minuten warten.
3. Im IONOS-Kundencenter prüfen: Der AAAA-Eintrag stimmt. **Wurde ungewollt ein A-Eintrag angelegt oder geändert?** Das ist die wichtigste offene Frage.
4. API-Key eintragen, `BB_ACME_SERVER=letsencrypt_test`. Nach einigen Minuten meldet die Diagnose ein Zertifikat.
5. Erst danach auf `letsencrypt` umstellen. Dazu das Testzertifikat löschen: `docker compose exec node rm /config/tls/kette.pem`, dann `docker compose up -d`.

### M4 – Portfreigabe (FRITZ!Box)
1. Internet > Freigaben > Portfreigaben > Gerät für Freigaben hinzufügen, den Node wählen.
2. Neue Freigabe: Protokoll UDP, Port aus `BB_WG_PORT`, Internetzugriff über IPv6.
3. Beim Bruder `docker compose exec node node diagnose`: „Tunnel zum Bruder“ steht auf OK.
4. Testweise beim Bruder die Freigabe löschen und dessen Router neu starten: Der Tunnel muss trotzdem wieder entstehen.

### M5 – Zwangstrennung
Beide Router gleichzeitig neu verbinden. Nach höchstens 5 Minuten steht der Tunnel wieder.
