# TandemBackup – Architektur (Phase 0)

Stand: 30.12.2026. Status: **freigegeben, einschließlich der fünf Änderungen aus Abschnitt 9.** Phase 1 ist umgesetzt.

Kennzeichnung: **[belegt]** = im Prototyp ausgeführt, **[Quelle]** = in Doku oder Quellcode gelesen, **[offen]** = noch nicht geprüft.

## 1. Ergebnis in Kürze

- Die Weiterleitung ohne Schlüssel funktioniert mit unverändertem `restic` 0.20.0 und `rest-server` 0.15.0. **[belegt]**
- Eigenentwicklung statt Backrest (Abschnitt 8).
- Die Vorgaben tragen. An fünf Stellen widersprechen sie sich oder lassen eine Lücke. Die Änderungen dazu sind freigegeben (Abschnitt 9).
- Wichtigster neuer Befund: Im gemeinsamen Repository kann ein übernommenes Gerät zwar nichts löschen, aber **künftige Sicherungen anderer Geräte unbrauchbar machen** (Abschnitt 5.3). **[belegt]**

## 2. Aufbau

```mermaid
flowchart LR
  subgraph A["Haushalt A"]
    G1["Geräte mit Agent + restic<br/>(Passwort nur hier)"]
    V1["Verwaltungsgerät<br/>(Agent, Signaturschlüssel)"]
    subgraph NA["Node A (Docker)"]
      ZA["node: Zugriffsschicht, Web, Weiterleitung"]
      RA["rest-server<br/>append-only"]
      WA["rest-server<br/>Wartung, nur im Fenster"]
      FA["netz: WireGuard, nftables"]
    end
    DA[("Eigene Repos<br/>Gast-Repo B<br/>Rückfallstände")]
  end
  subgraph B["Haushalt B"]
    NB["Node B, gleich aufgebaut"]
    DB[("Eigene Repos<br/>Gast-Repo A<br/>Rückfallstände")]
  end
  G1 -- "HTTPS, Heimnetz" --> ZA
  V1 -- "HTTPS, Heimnetz" --> ZA
  ZA --> RA --> DA
  ZA -.-> WA -.-> DA
  ZA -- "WireGuard, nur IPv6" --> NB --> DB
```

### Container

| Container | Netz | Rechte | Aufgabe |
|---|---|---|---|
| `netz` | Host | nur `NET_ADMIN` | WireGuard-Schnittstelle, eigene `nftables`-Tabelle, Adressabgleich |
| `node` | Host | ohne Root, ohne Capabilities, schreibgeschütztes Dateisystem | Web, API, Zugriffsschicht, Weiterleitung, `acme.sh`, `rest-server` als Unterprozesse |

`node` und `netz` sprechen über einen Unix-Socket mit wenigen festen Befehlen (Peer setzen, Status lesen).

**Warum Host-Netz auch für `node`:** Veröffentlichte Docker-Ports werden vor den Regeln der Host-Firewall umgeleitet **[Quelle]**. Ohne veröffentlichte Ports gibt es dieses Problem nicht, und die echte Absenderadresse bleibt sichtbar. Der Preis ist weniger Netzwerkisolation des Containers. Der Integrationstest prüft beides mit zwei nachgestellten Standorten **[belegt]**; der Start im Netz eines echten Hosts steht noch aus **[offen]**.

**Zwei `rest-server`-Prozesse:** `--append-only` und `--max-size` gelten je Prozess, nicht je Nutzer **[Quelle]**. Deshalb läuft ständig eine Instanz mit Append-only und nur im Wartungsfenster eine zweite ohne. Beide lauschen nur auf `127.0.0.1` und verlangen ein bei jedem Start neu erzeugtes Zugangsgeheimnis. Das Gastkontingent setzt die Zugriffsschicht durch.

### Ablage auf dem Datenträger

```
<speicher>/
  .tandembackup-datentraeger   Kennung; fehlt sie, verweigert der Node jeden Schreibzugriff
  eigene/<repo-id>/            normales restic-Repository
  gast/<repo-id>/              Kopie des Partners, normales restic-Repository
  rueckfall/<datum>/…          Hardlinks auf Repository-Dateien
```

- Alles liegt auf **einem** Dateisystem und in **einem** Mount. Hardlinks über Mount-Grenzen schlagen fehl.
- Nötig ist ein Dateisystem mit Hardlinks, z. B. ext4, XFS oder Btrfs. exFAT und FAT32 lehnt der Assistent ab.
- Ein Hardlink ist keine zweite Kopie der Daten. Er schützt vor Löschung, nicht vor defekten Sektoren. Dagegen hilft nur die Kopie beim Partner.

## 3. Weiterleitung ohne Schlüssel

### Ablauf

1. Auflisten: `snapshots` → `index` → `data` → `keys`.
2. `config` vergleichen oder erstmals anlegen. Bei Abweichung abbrechen.
3. Senden: `keys` → `data` → `index` → `snapshots`, nur Fehlendes. Vor dem Senden Prüfsumme gegen Dateiname prüfen.
4. Bei einer beschädigten Datei die folgenden Stufen auslassen, melden und die Datei aus der anderen Kopie reparieren.

**Die Reihenfolge beim Auflisten ist genauso wichtig wie beim Senden.** restic schreibt `data`, dann `index`, dann `snapshots`. Wer in derselben Richtung auflistet, während ein Gerät sichert, überträgt einen Snapshot, dessen Daten fehlen. Die Gegenprobe im Prototyp erzeugt genau diesen Defekt.

### Löschabgleich im Wartungsfenster

1. Rückfallstand anlegen.
2. Neue Dateien übertragen (`prune` packt um).
3. Löschen in Gegenrichtung: `snapshots` → `index` → `data`.

### Nachweise

Ausführen: `prototype/weiterleitung/alle.sh` (Dauer rund 16 s). Alle Punkte **[belegt]**, mit kleinen Datenmengen auf amd64 und ohne Tunnel.

| Nachweis | Ergebnis |
|---|---|
| Abbruch bei jeder Datei, jeweils mitten im Upload | Kopie nach jedem Abbruch fehlerfrei (`restic check`), nächster Lauf setzt fort |
| Restore nur vom Datenträger B mit normalem `restic` | Prüfsummen identisch |
| Sicherung läuft während der Weiterleitung | Kopie konsistent, neuer Snapshot folgt im nächsten Lauf |
| Löschen und Überschreiben im Append-only-Modus | in allen Verzeichnissen abgelehnt (403) |
| Upload mit falscher Prüfsumme | in allen vier Verzeichnissen abgelehnt (400) |
| Beschädigte Datei auf A | erkannt, nicht gesendet, aus B repariert |
| Zwei Geräte mit denselben 60 MB | 61 MB auf A, 61 MB auf B |
| Löschabgleich mehrfach abgebrochen | Kopie nach jedem Abbruch fehlerfrei, am Ende gleich |
| Gelöschter Snapshot aus dem Rückfallstand | vollständig wiederhergestellt |

### Lücken in rest-server, die der Node schließt

- `config` wird direkt unter dem endgültigen Namen geschrieben, ohne `fsync` **[Quelle]**. Ein Stromausfall beim Anlegen kann eine unvollständige Datei hinterlassen. `config` ist auch die einzige Datei ohne Prüfsumme im Namen. Der Node schreibt sie deshalb sicher auf den Datenträger, merkt sich ihre Prüfsumme und vergleicht beide Kopien.
- Lock-Dateien sind auch im Append-only-Modus löschbar **[Quelle]**. Ein übernommenes Gerät kann Sperren setzen oder entfernen. Während der Wartung sperrt daher die Zugriffsschicht, nicht das restic-Lock.

## 4. Rechtematrix

„Lesen“ heißt: verschlüsselte Dateien abrufen. Klartext sieht nur, wer das Repository-Passwort hat.

| Wer | Eigenes Repo auf eigenem Node | Kopie beim Partner | Rückfallstände | Klartext |
|---|---|---|---|---|
| Gerät | lesen, anfügen | lesen, über den eigenen Node | – | ja: gemeinsames bzw. eigenes Repo |
| Verwaltungsgerät | lesen, anfügen; löschen nur im Wartungsfenster | lesen; Löschliste signieren | – | ja |
| Eigener Node (Dienst) | lesen, anfügen, reparieren; öffnet das Fenster | lesen, anfügen; signierte Löschliste einreichen | anlegen, nach Ablauf löschen | nein |
| Node des Partners | kein Zugriff | speichert sie; löscht nur nach gültiger Löschliste | eigene anlegen, nach Ablauf löschen | nein |
| Webnutzer (Admin) | Status, Geräte sperren | Status | Dauer einstellen | nein |
| Dieb eines Datenträgers | verschlüsselte Dateien | verschlüsselte Dateien | verschlüsselte Dateien | nein |

Wer auf einem Node Root ist, kann dort alles löschen. Das verhindert keine Software auf diesem Node. Dagegen schützt die Kopie am anderen Standort.

## 5. Bedrohungsmodell

### 5.1 Übersicht

| Angriff | Schutz | Was bleibt |
|---|---|---|
| Datenträger oder Node gestohlen | Verschlüsselung durch restic auf dem Gerät, Passwort nie auf dem Node | Größen, Zeitpunkte und Anzahl der Dateien sichtbar. Geheimnisse des Nodes (WireGuard, API-Key, TLS) müssen gewechselt werden |
| Passwort erraten | Passwort wird erzeugt (mindestens 128 Bit), nicht frei gewählt | `keys/` liegt bei beiden Partnern; ein schwaches Passwort wäre offline angreifbar |
| Node übernommen | Agent kennt nur feste Aufträge, neue Pfade nur am Gerät | Angreifer kann die lokale Kopie zerstören, Sicherungen verhindern und Status fälschen |
| Falscher Agent als Update untergeschoben | Herkunftsnachweis, geprüft am Gerät (5.5) | wer das GitHub-Konto oder den Release-Ablauf übernimmt, kann echte Releases erzeugen |
| Übernommener Node will beim Partner löschen | signierte Löschliste (5.2), Rückfallstand | keine Löschung ohne Verwaltungsgerät |
| Gerät übernommen | Append-only, eigene Zugangsdaten, sperrbar | liest alles im gemeinsamen Repository; Index-Vergiftung (5.3); kann das Kontingent füllen |
| Verwaltungsgerät übernommen | Rückfallstände auf beiden Nodes, Abbruch bei auffällig vielen Löschungen | stärkste Rolle im System: nach Ablauf der 14 Tage sind gelöschte Stände weg |
| Snapshots mit falschem Datum | nur `--keep-within`, Prüfung auf Auffälligkeiten (5.4) | siehe 5.4 |
| Fremder aus dem Internet | nur ein UDP-Port, WireGuard mit PSK, Absenderprüfung | die Absenderprüfung ist eine Zusatzhürde und **kein** Ersatz für WireGuard: IPv6-Absender sind fälschbar, DNS ist manipulierbar |
| Partner ist neugierig | nur Gast-Repo und Status-API durch den Tunnel | Datenmenge und Zeitpunkte sind unvermeidbar sichtbar |
| IONOS-API-Key gestohlen | bleibt nur auf dem eigenen Node, maskiert, nicht geloggt | vermutlich Zugriff auf alle Domains des Kontos (Abschnitt 6) |

### 5.2 Löschliste beim Partner

Der Auftrag sieht vor, dass der **Node** beim Partner Löschungen anfordert. Ein übernommener Node A könnte dann im Wartungsfenster die Kopie bei B leeren. Das widerspricht Abnahmekriterium 6.

Vorschlag: Das Verwaltungsgerät signiert die Liste der zu löschenden Dateien (Ed25519). Der Node reicht sie nur weiter, B prüft die Signatur. Den öffentlichen Schlüssel bestätigen beide Partner einmalig per Prüfcode am Telefon.

### 5.3 Index-Vergiftung im gemeinsamen Repository **[belegt]**

Ein übernommenes Gerät lädt einen gültigen Index hoch, der Daten nennt, die es gar nicht gibt. Sichert danach ein anderes Gerät genau diese Daten, hält restic sie für vorhanden und überträgt sie nicht. Die Sicherung endet ohne Fehler (Exit 0), der Restore scheitert.

- Der Angreifer muss den Inhalt vorher kennen. Private Fotos trifft das nicht, verbreitete Dateien schon.
- Der Node kann es ohne Schlüssel nicht erkennen. `restic check` erkennt den getesteten Fall.
- Gegenmaßnahmen: tägliches `restic check` auf dem Verwaltungsgerät, regelmäßig mit Datenprüfung, monatlicher Test-Restore.
- Vollständigen Schutz bietet nur ein eigenes Repository je Gerät. Empfehlung: gemeinsam für vertrauenswürdige PCs, **eigenes Repository für Smartphones**.

### 5.4 Aufbewahrung **[belegt]**

Test: 3 echte Snapshots, dazu 5 gefälschte, einer davon zehn Jahre in der Zukunft.

| Regel | Echte Snapshots gelöscht |
|---|---|
| `--keep-last 3` | 3 von 3 |
| `--keep-weekly 3` | 2 von 3 |
| `--keep-within-weekly 1m` | 0 von 3 (in diesem Test) |
| `--keep-within 30d` | 0 von 3 |

`--keep-within-weekly` behält einen Snapshot je Woche; ein passend datierter falscher kann den echten verdrängen. Der Test deckt diesen Fall nicht ab. Verlässlich ist nur das einfache `--keep-within`. Vorschlag für den Standard: `--keep-within 1y`. Das kostet mehr Platz als eine ausgedünnte Aufbewahrung, wie viel, hängt von der Änderungsrate ab.

Zusätzlich bricht das Verwaltungsgerät vor `forget` ab, wenn Snapshots in der Zukunft liegen, die Zeit im Snapshot deutlich vom Eingang beim Node abweicht oder ungewöhnlich viel gelöscht würde.

### 5.5 Updates des Agents

Der Agent lädt neue Pakete vom eigenen Node, vertraut ihm dabei aber nicht. Der Node nennt nur eine Version, er kann kein Update auslösen. Das geht nur am Gerät mit Administratorrechten oder durch die dort eingeschaltete Automatik.

Vor der Installation prüft `internal/herkunft` mit der Bibliothek `sigstore-go`:
1. Der Nachweis passt zur SHA-256-Summe des Pakets, und die Signatur stimmt.
2. Das Zertifikat stammt von Sigstore und nennt genau dieses Repository, den Ablauf `release.yml` und einen Versions-Tag. Der Eintrag im Transparenzprotokoll ist vorhanden.
3. Name und Version gehören zu diesem System, und die Version aus dem Zertifikat ist höher als die laufende. Ältere Versionen mit bekannten Lücken lassen sich so nicht unterschieben.

Paket und Nachweis liegen dabei in einem Ordner, den nur Administratoren ändern können. Es gibt keinen Signaturschlüssel, der gestohlen werden könnte: Sigstore stellt je Release ein kurzlebiges Zertifikat für den Ablauf bei GitHub aus.

Die öffentlichen Schlüssel von Sigstore stecken im Agent (`trusted_root.json`), damit die Prüfung ohne Internet geht. Wechselt Sigstore sie, braucht ein alter Agent einmal eine Installation von Hand. Vor einem Release erneuern: `go run ./internal/herkunft/wurzel`.

Unter Linux läuft `dpkg` in einer eigenen Einheit von systemd, unter Windows das Installationsprogramm ohne Fragen. Es benennt laufende Programme um, statt sie zu überschreiben, und stellt sie bei einem Fehler wieder her.

## 6. Netzwerk

### Regeln (eigene Tabelle `inet tandembackup`)

- WireGuard-Port: nur Absender aus dem Set `gegenstelle`, sonst still verwerfen.
- Web und Geräte-Upload: nur aus dem Heimnetz, nicht aus dem Tunnel. Das Set der Heimnetz-Präfixe folgt dem wechselnden IPv6-Präfix.
- Tunnel: nur Gast-Repo und Status-API auf der eigenen `/128`-Adresse. Weiterleitung vom Tunnel ins Heimnetz wird verworfen, auch wenn Docker auf dem Host IPv6-Forwarding einschaltet.
- Fällt DNS aus, bleibt das Set unverändert. Startet `netz` ohne bekannte Adresse, ist das Set leer und damit alles gesperrt.

In `nftables` ist ein `drop` endgültig, ein `accept` gilt nur für die eigene Tabelle. Sperrt eine vorhandene Host-Firewall den Port, können wir ihn nicht öffnen. Die Diagnose meldet das, ändert aber nichts.

### Nachweise aus Phase 1

Ausführen: `test/integration/lauf.sh`. Zwei Standorte mit den echten Images, dazu Router, Angreifer von außen, Test-DNS, nachgebaute IONOS-API und Pebble als Zertifizierungsstelle. **[belegt]**

| Nachweis | Ergebnis |
|---|---|
| Beide IPv6-Adressen wechseln gleichzeitig | Tunnel steht nach 119 s wieder (DNS-Abstand 60 s) |
| Angreifer mit gestohlenem WireGuard-Schlüssel und PSK an fremder Adresse | kein Handshake |
| DNS-Ausfall, leere, mehrfache oder private Einträge | alte Adresse bleibt, Sperre bleibt |
| Portscan von außen über alle TCP-Ports | keiner offen |
| Portscan durch den Tunnel | nur die Status-API |
| Partner hebt seine eigene Beschränkung auf und zielt ins Heimnetz | verworfen |

### DNS und Zertifikate

- **DynDNS:** Der Node setzt seinen AAAA-Eintrag direkt über die DNS-API (`/dns/v1/zones/{zone}/records`) mit dem API-Key, der auch für die Zertifikate nötig ist **[Quelle]**. Er ändert nur AAAA-Einträge des eigenen Namens und löscht dort überzählige, weil der Partner genau eine Adresse erwartet. Die frühere Update-URL ist entfallen: Sie war ein zweites Geheimnis ohne Gewinn, da der Key ohnehin auf dem Node liegt.
- **API-Key:** Beim Anlegen wird nur ein Name abgefragt, eine Einschränkung auf Domains habe ich nicht gefunden. Wir gehen daher von Vollzugriff aus. Limit: 1200 Anfragen je Stunde und Key **[Quelle]**.
- **Zertifikate:** Let's Encrypt verkürzt die Laufzeit am 10.02.2027 auf 64 und am 16.02.2028 auf 45 Tage **[Quelle]**. Erneuert wird nach etwa zwei Dritteln der Laufzeit, nicht nach festen 60 Tagen.
- **Eigene Adresse der Weboberfläche:** Tunnel und DynDNS nutzen `hostname`, Browser und Geräte `web_hostname` (leer = `hostname`). Das Zertifikat gilt genau für diesen einen Namen, nie als Wildcard: Ein gestohlener Schlüssel taugt so nicht für andere Dienste der Domain. Den DNS-Eintrag für `web_hostname` setzt der Node nicht, er gehört ins interne DNS.
- **Docker:** Debian 13 liefert Docker 26.1.5. Der nftables-Modus von Docker gilt noch als experimentell **[Quelle]** und wird nicht vorausgesetzt.

### Namen im Heimnetz

`node.<domain>` muss im Heimnetz zur lokalen Adresse führen, auch ohne Internet. Eine FRITZ!Box blockiert solche Antworten standardmäßig (DNS-Rebind-Schutz) und braucht eine Ausnahme **[Quelle]**. Ohne Internet fällt die Namensauflösung ganz weg.

Vorschlag: Der Agent merkt sich die lokale Adresse des Nodes und stellt `restic` einen Zugang auf `127.0.0.1` bereit. Das Zertifikat prüft er weiterhin gegen den Namen. Windows, Linux und Proxmox arbeiten so ohne DNS. Android braucht die FRITZ!Box-Ausnahme und eine funktionierende Namensauflösung.

## 7. Geräte

- **Proxmox VE:** `vzdump --stdout` je Gast direkt in `restic`, ein Snapshot je VM. Bei VMs steht `internal/vma` dazwischen: Proxmox schreibt alle 3,8 MB eine zufällige Kennung und wechselt die Reihenfolge der Blöcke, restic erkennt deshalb wenig wieder. Der Filter sortiert und setzt eine feste Kennung. Die Datei bleibt eine normale VMA für `qmrestore`, `test/vma.sh` prüft das mit dem Programm von Proxmox. Unvollständige oder beschädigte Ströme brechen die Sicherung ab. Ohne Proxmox Backup Server wird jede VM bei jeder Sicherung ganz gelesen. Proxmox hat seit August 2026 eine offizielle arm64-Ausgabe von VE, die Raspberry Pi nicht unterstützt; ein offizieller Backup Server für arm64 ist nicht angekündigt **[Quelle]**. Der Ausschluss bleibt richtig.
- **Gleichzeitige Sicherungen:** Sichern zwei Geräte zur selben Zeit dieselben neuen Daten, speichert restic sie doppelt. Das nächste Aufräumen entfernt die Dopplung **[belegt]**.
- **Android:** ResticDroid 0.4.0 (F-Droid, GPL-3.0, ab Android 8) unterstützt REST-Server, Zeitplan und WLAN-Bedingung **[Quelle]**.
  - Die App führt nach jeder Sicherung selbst `forget` aus, je nach Einstellung. Am Append-only-Node scheitert das, die Anleitung muss es abschalten.
  - Einen QR-Import nennt die README nicht. Vorgesehen ist daher Kopieren.
  - Ersatz: Resticopia 0.8.7 (F-Droid, GPL-2.0).
- **Raspberry Pi 4:** Der Prozessor hat keine SHA-Beschleunigung. Dauer von Prüfsummen und RAM-Bedarf messen wir auf echter Hardware. **[offen]**

## 8. Backrest: Basis oder Eigenentwicklung?

Empfehlung: **Eigenentwicklung**, ohne Code aus Backrest.

| | Backrest 1.15.1 | Bedarf hier |
|---|---|---|
| Rolle | verwaltet restic dort, wo auch das Passwort liegt | Node ohne Passwort |
| Mehrere Geräte | „experimentell“, laut Doku keine harte Sicherheitsgrenze zwischen Parteien, die sich nicht vertrauen | genau diese Grenze ist Priorität 2 |
| Fernsteuerung | Server darf auf Wunsch Repos und Pläne der Clients ändern, Hooks führen Befehle aus | nur feste Aufträge |
| Weiterleitung, Tunnel, Kontingent, Wartungsfenster | in der gelesenen Doku nicht beschrieben | Kern des Projekts |

Übernehmen ließen sich vor allem Snapshot-Browser und Zeitplanung. Das wiegt den Umbau und die Bindung an GPL-3.0 nicht auf.

## 9. Entscheidungen

### Freigegebene Änderungen am Auftrag

1. **Signierte Löschliste** statt Löschung allein durch den Node (5.2).
2. **Pfade und Dateinamen nur am Gerät.** Laut Abschnitt 2 und 6 soll die Weboberfläche Sicherungspläne verwalten und das Durchsuchen von Snapshots anzeigen. Kriterium 2 verlangt, dass auf dem Node keine Dateinamen zu finden sind. Vorschlag: Der Node zeigt nur Planname, Zeitplan, Größen und Fehlercodes. Pfade und Snapshot-Inhalte zeigt ausschließlich der Agent auf dem Gerät: unter Linux und Proxmox VE die Kommandozeile über einen Socket nur für root, unter Windows ein eigenes Programm über eine Named Pipe nur für Administratoren. Eine zweite Pipe gibt angemeldeten Benutzern nur Kurzstatus und „Jetzt sichern“.
3. **Standard-Aufbewahrung** `--keep-within 1y` statt ausgedünnter Regeln (5.4).
4. **Eigenes Repository für Smartphones** als Vorauswahl, gemeinsames für PCs (5.3).
   Ausnahme von „der Node kann nichts lesen“: Der Node liefert Agent-Pakete aus. Ein übernommener Node könnte neuen Installationen ein verändertes Paket geben. Agents aktualisieren sich deshalb nie von selbst, und Pakete aus einem GitHub-Release lassen sich per Herkunftsnachweis prüfen.
5. **Lokaler Zugang im Agent**, damit Sicherungen ohne Internet und DNS laufen (Abschnitt 6).

### Angaben von dir

| Frage | Nötig ab |
|---|---|
| Hat jeder Standort öffentliches IPv6 mit UDP-Freigabe? Ist es keiner, trägt das Konzept nicht | Test am echten Standort |
| Router-Modelle, Node-Hardware mit RAM | Test am echten Standort |
| Repository-Name (Lizenz: Apache-2.0, entschieden) | Veröffentlichung |
| Datenträger, Dateisystem und Platz für den Partner | Phase 2 |
| Upload und Datenmenge (Erstbefüllung per USB oder Leitung) | Phase 2 |
| Welches Gerät je Haushalt läuft oft genug als Verwaltungsgerät? | Phase 2 |
| Proxmox-Versionen, Zahl der Windows-, Linux- und Android-Geräte | Phase 4 |

Domains und Schlüssel trägst du später selbst in `.env` ein.

## 10. Quellen

- restic: [Append-only und forget](https://restic.readthedocs.io/en/stable/060_forget.html), [REST-Protokoll](https://github.com/restic/restic/blob/master/doc/REST_backend.rst)
- rest-server: [Quellcode `repo/repo.go`](https://github.com/restic/rest-server/blob/master/repo/repo.go)
- IONOS: [DynDNS einrichten](https://www.ionos.de/hilfe/domains/ip-adresse-konfigurieren/dynamisches-dns-ddns-einrichten-bei-company-name/), [Developer Portal](https://developer.hosting.ionos.de/docs/getstarted), [acme.sh-Plugin](https://github.com/acmesh-official/acme.sh/blob/master/dnsapi/dns_ionos.sh)
- Let's Encrypt: [64 Tage](https://letsencrypt.org/2026/10/07/64-day-certs.html), [Zeitplan bis 45 Tage](https://letsencrypt.org/2025/12/02/from-90-to-45)
- Docker: [Paketfilter und Firewalls](https://docs.docker.com/engine/network/packet-filtering-firewalls/)
- FRITZ!Box: [DNS-Rebind-Schutz](https://en.avm.de/service/knowledge-base/dok/FRITZ-Box-4020/663_No-DNS-resolution-of-private-IP-addresses)
- Backrest: [Multihost Sync](https://garethgeorge.github.io/backrest/docs/multihost)
- Android: [ResticDroid](https://github.com/JayXT/ResticDroid), [Resticopia](https://f-droid.org/en/packages/org.dydlakcloud.resticopia/)
- Proxmox: [VE für arm64](https://proxmox.com/en/about/company-details/press-releases/proxmox-virtual-environment-launches-official-arm64-support), [Einordnung zum Raspberry Pi](https://itsfoss.com/news/proxmox-virtual-environment-arm64-support/)
