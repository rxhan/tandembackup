# Handbuch

1. [Node einrichten](#1-node-einrichten) · 2. [Geräte](#2-geräte) · 3. [Wiederherstellen](#3-wiederherstellen) · 4. [Große Erstsicherung per USB](#4-große-erstsicherung-per-usb) · 5. [Updates und Rückkehr](#5-updates-und-rückkehr) · 6. [Node ersetzen](#6-node-ersetzen) · 7. [Hilfe bei Problemen](#7-hilfe-bei-problemen)

Alle `docker compose`-Befehle laufen auf dem Node im Ordner `tandembackup`. „Partner“ meint den Haushalt, mit dem du die verschlüsselten Kopien tauschst.

## 1. Node einrichten

**Datenträger.** SSD oder Festplatte mit ext4, dauerhaft in `/etc/fstab` eingetragen, mit der Option `nofail`. Keine SD-Karte. Fehlt die Platte später, schreibt der Node nichts.

**Starten.** Beide Befehle aus der [README](../README.md#schnellstart) ausführen. `sudo ./install.sh /mnt/backup --pruefen` prüft nur und verändert nichts.

**Assistent.** Im Browser die angezeigte Adresse öffnen. Beim ersten Mal warnt der Browser, weil es noch kein Zertifikat gibt.

| Schritt | Was du brauchst |
|---|---|
| Zugang | Einmalcode, neues Passwort für die Oberfläche |
| Speicher | nichts |
| IONOS und Domain | Domain, freier Name davor (z. B. `node`), API-Key aus dem IONOS Developer Portal. Den DNS-Eintrag legt der Node selbst an |
| Zertifikat | erst Probelauf, dann echtes Zertifikat |
| WireGuard | UDP-Port im Router freigeben, nur IPv6 |
| Partner | Einladung schicken, Antwort einlesen, Prüfcode am Telefon vergleichen |
| Erstes Gerät, Notfallblatt | siehe unten |

**Danach öffnest du den Node über seinen Namen**, zum Beispiel `https://node.example.com:8443`. Findet der Browser ihn nicht: In der FRITZ!Box unter Heimnetz > Netzwerk > Netzwerkeinstellungen den Namen beim DNS-Rebind-Schutz als Ausnahme eintragen.

**Eigene Adresse der Weboberfläche.** Soll sie anders heißen als der Node, trägst du unter „IONOS und Domain“ einen zweiten Namen ein, zum Beispiel `backup.example.com`. Er muss in einer Domain deines IONOS-Kontos liegen. Das Zertifikat gilt dann genau für diesen Namen, unter dem Namen des Nodes warnt der Browser. Den Eintrag legst du nur in deinem internen DNS an; bei IONOS steht während der Ausstellung kurz ein TXT-Eintrag. Name und Domain erscheinen in den öffentlichen Zertifikatslisten (Certificate Transparency), die Oberfläche bleibt aber nur aus dem Heimnetz erreichbar. Geräte koppelst du mit diesem Namen.

**Gotify.** Unter „Einstellungen“ > „Benachrichtigungen“ die Adresse deines Gotify-Servers und den Token einer dort angelegten App eintragen, dann „Testnachricht senden“. Der Server braucht `https://` mit gültigem Zertifikat und eine öffentliche Adresse; Ziele im Heimnetz sind gesperrt.

**Später ändern.** Alle Angaben des Assistenten stehen auch unter „Einstellungen“. Neue Adresse oder neuer UDP-Port: Dein Tandempartner trägt sie bei sich unter Einstellungen > Partner nach, und auf deinen Geräten änderst du die Adresse im Agent auf der Startseite, unter Linux mit `sudo tandembackup-agent adresse NEUE-ADRESSE`. Ein alter DNS-Eintrag bleibt bei IONOS stehen und lässt sich dort löschen.

**Verwaltungsgerät.** Unter „Geräte“ ein Gerät bestimmen, das oft läuft und gut geschützt ist. Es räumt auf, prüft und testet monatlich die Kopie beim Partner. Der Partner muss den Prüfcode dieses Geräts einmal bestätigen.

## 2. Geräte

Unter „Geräte“ im Node einen Kopplungscode erzeugen. Er gilt einmal und 15 Minuten. Dort lädst du auch den Agent herunter, passend zur Version deines Nodes. Neue Versionen: siehe [Agent aktualisieren](#agent-aktualisieren).

- **Windows 10/11:** `tandembackup-agent-setup.exe` ausführen, danach „TandemBackup“ im Startmenü öffnen. Windows fragt nach Administratorrechten, weil dort das Passwort deiner Sicherungen liegt. Das Symbol im Infobereich zeigt ohne diese Rechte, ob alles läuft: grün gut, orange Hinweis, rot Problem. Über das Symbol startest du auch eine Sicherung.
- **Debian, Ubuntu, Raspberry Pi OS:** den im Node angezeigten Befehl zum Herunterladen und Installieren ausführen, danach `sudo tandembackup-agent einrichten`. Der Befehl fragt alles Nötige ab. Auch danach läuft alles über die Kommandozeile, siehe unten.
- **Proxmox VE:** wie Debian, auf dem Host. `einrichten` bietet einen Plan für alle VMs an, einzelne wählt `plan-vm`. Der Agent sichert die VMs einzeln und dazu die Host-Konfiguration.
- **Android:** siehe unten.

![Windows-Programm, Sicherungspläne](bilder/windows-plaene.png)
*Sicherungspläne im Windows-Programm, Beispieldaten*

### Kommandozeile (Linux, Proxmox VE)

Alle Befehle brauchen `sudo`, `tandembackup-agent hilfe` zeigt die vollständige Liste.

    tandembackup-agent zustand                              Stand der Dinge
    tandembackup-agent plan --ohne '*.tmp' Daten 20:00 /home /etc
    tandembackup-agent plan-vm VMs 02:00 100 101            ohne Nummern: alle
    tandembackup-agent sichern                              jetzt sichern
    tandembackup-agent adresse backup.example.com:8443      neue Adresse des Nodes

Der Agent öffnet keinen Port. Seinen Socket in `/var/lib/tandembackup-agent` erreicht nur root.

### Verpasste Sicherungen

War das Gerät zur geplanten Zeit aus, im Ruhezustand oder unterwegs, startet die Sicherung, sobald es wieder läuft und den Node erreicht. Das lässt sich je Plan abschalten: unter Windows mit dem Haken „Nachholen, wenn das Gerät dann aus oder unterwegs war“, sonst mit `sudo tandembackup-agent nachholen aus NAME`. Dann beginnt eine Sicherung höchstens eine Stunde nach der geplanten Zeit, sonst erst am nächsten Tag. Wartet sie nur auf eine andere Aufgabe des Agents, läuft sie trotzdem.

### Links

Symbolische Links sichert der Agent als Verweis, ohne den Inhalt dahinter. Liegt das Ziel außerhalb der Ordner im Plan, nimm es zusätzlich auf. Nur wenn ein Ordner im Plan selbst ein Link ist, sichert der Agent auch sein Ziel. In der Sicherung steht der Inhalt dann unter dem Pfad des Ziels. Harte Links bleiben verbunden und brauchen nur einmal Platz.

### Platz für VMs

Die erste Sicherung einer VM braucht etwa so viel Platz wie ihre belegten Daten nach Komprimierung, jede weitere nur die Änderungen. Der Agent sichert nur Gäste des eigenen Hosts. In einem Cluster braucht jeder Host einen Agent.

### Datenträger voll

Der Node lässt immer 1 GB frei. Ist der Rest belegt, scheitern neue Sicherungen, vorhandene bleiben erhalten. Nach Plan versucht es das Gerät dann nach sechs Stunden erneut, „Jetzt sichern“ geht sofort. Eine abgebrochene Sicherung hinterlässt Reste. „Aufräumen“ entfernt sie, der Platz wird aber erst frei, wenn der Rückfallstand abläuft (üblich 14 Tage). Plane deshalb vor der ersten Sicherung einer VM genug Platz ein, auf beiden Nodes.

### Notfallblatt

Der Agent erzeugt das **Notfallblatt**. Zweimal drucken und getrennt aufbewahren. Erst nach Eingabe des Prüfcodes vom Blatt beginnen die Sicherungen.

Der Node liefert die Pakete im Heimnetz ohne Anmeldung aus. Wer ihm dabei nicht vertrauen will, nimmt sie aus einem Release auf GitHub und prüft sie: `sha256sum -c SHA256SUMS --ignore-missing` und `gh attestation verify <Datei> --repo rxhan/tandembackup`.

### Android

Die Sicherung übernimmt die freie App [ResticDroid](https://f-droid.org/packages/io.github.jayxt.resticdroid) (ab Android 8). Sie ist nur auf Englisch verfügbar.

1. Im Node unter „Geräte“ > „Gerät hinzufügen“ „Android“ wählen. Die Zugangsdaten nur jetzt kopieren, am einfachsten im Browser des Handys.
2. In der App unter **Repositories** ein neues vom Typ **REST** anlegen: Adresse, Benutzername und Zugangspasswort eintragen.
3. Als Repository-Passwort ein eigenes langes Passwort wählen und **aufschreiben**. Es ist nicht das Zugangspasswort.
4. Unter **Profiles** eine Vorlage wählen, zum Beispiel Fotos, und dieses Repository zuordnen. Zeitplan einstellen, als Bedingung ein ungedrosseltes Netz (*unmetered network*) oder dein WLAN.
5. **Retention** (automatisches Löschen) im Profil abschalten. Der Node lehnt Löschen ab, und die App würde Fehler melden.
6. Einmal von Hand starten. Danach zeigt der Node das Handy mit Zeitpunkt der letzten Sicherung.

Ohne Root enthalten sind Fotos, Videos, Downloads und andere freie Ordner. Nicht enthalten sind App-interne Daten, zum Beispiel Chatverläufe. Dafür die Sicherung der jeweiligen App nutzen. Das Handy braucht im Heimnetz die Rebind-Ausnahme aus Abschnitt 1. Alte Handy-Sicherungen werden nicht automatisch gelöscht.

## 3. Wiederherstellen

**Einzelne Dateien unter Windows:** TandemBackup öffnen > „Wiederherstellen“ > „Stände laden“ > Stand wählen > Dateien ankreuzen > Zielordner. Ist der eigene Node beschädigt, vorher „Kopie beim Partner“ wählen.

**Einzelne Dateien unter Linux:** Ist der eigene Node beschädigt, bei jedem Befehl `--partner` ergänzen.

    sudo tandembackup-agent staende
    sudo tandembackup-agent dateien STAND /home
    sudo tandembackup-agent wiederherstellen STAND --ziel /tmp/zurueck /home/bilder

![Windows-Programm, Wiederherstellen](bilder/windows-wiederherstellen.png)

**VM oder Container:** auf dem Proxmox-Host `sudo tandembackup-agent vm-wiederherstellen STAND NEUE-ID SPEICHER`. Es entsteht immer eine neue VM mit neuer ID.

**Gerät verloren:** altes Gerät im Node sperren, neues koppeln, „Vorhandenem Repository beitreten“ und das Passwort vom Notfallblatt eingeben.

**Alles verloren:** Die Platte des Partners holen, an einen Linux-Rechner anschließen und `restic` installieren:

    restic -r /mnt/platte/gast/<Repository> --no-lock snapshots
    restic -r /mnt/platte/gast/<Repository> --no-lock restore latest --target /tmp/wiederhergestellt

Kennung und Passwort stehen auf dem Notfallblatt.

## 4. Große Erstsicherung per USB

Viele hundert GB dauern über die Leitung Tage. Schneller geht es mit einer Platte:

1. Beide Nodes koppeln, die Geräte zu Hause fertig sichern lassen. Unter „Geräte“ prüfen, dass keine Sicherung läuft.
2. USB-Platte an deinen Node anschließen und kopieren: `sudo rsync -a /mnt/backup/tandembackup/eigene/ /mnt/usb/eigene/`
3. Beim Partner: `docker compose stop`, dann
   `sudo rsync -a --ignore-existing /mnt/usb/eigene/ /mnt/backup/tandembackup/gast/` und
   `sudo chown -R 10001:10001 /mnt/backup/tandembackup/gast`, danach `docker compose up -d`.
4. Der Node überträgt nur noch, was seit dem Kopieren dazukam.

Auf der USB-Platte liegen nur verschlüsselte Daten.

## 5. Updates und Rückkehr

    docker compose pull && docker compose up -d

Vor einer Änderung an der Datenbank legt der Node von selbst eine Kopie an. Die beiden Nodes dürfen eine Zwischenversion auseinanderliegen.

### Agent aktualisieren

Zuerst den Node aktualisieren. Er bringt die passenden Agent-Pakete mit, die Geräte brauchen dafür kein Internet.

- **Windows:** Das Symbol im Infobereich meldet die neue Version. Im Fenster unter „Übersicht“ auf „Jetzt aktualisieren“ klicken. Symbol und Fenster starten sich danach selbst neu.
- **Linux, Proxmox VE:** `sudo tandembackup-agent update`
- **Automatisch:** an jedem Gerät einzeln einschaltbar, unter Windows mit dem Haken „Neue Versionen automatisch installieren“, sonst mit `sudo tandembackup-agent update-automatisch an`. Üblich ist aus. Eine laufende Sicherung geht vor.

Vor der Installation prüft das Gerät, dass das Paket wirklich aus einem Release von TandemBackup stammt und neuer ist als das vorhandene. Ein verändertes Paket wird abgelehnt, auch wenn es vom eigenen Node kommt. Mit selbst gebauten Images bietet der Node keine Updates an.

Geräte mit 0.1.0-beta.1 oder älter kennen diese Funktion noch nicht. Dort das neue Paket einmal von Hand herunterladen und darüber installieren, die Einstellungen bleiben. Das hilft auch, wenn ein sehr alter Agent den Nachweis nicht mehr prüfen kann.

**Node: Zurück zur vorigen Version:** In `.env` die alte Version eintragen, zum Beispiel `TB_VERSION=0.1.0`, dann `docker compose up -d`. Meldet der Node im Log, die Datenbank stamme von einer neueren Version, die Kopie zurückspielen:

    docker compose stop node
    docker compose run --rm --entrypoint sh node -c 'ls /config/node.db.vor-*'
    docker compose run --rm --entrypoint sh node -c 'cp /config/node.db.vor-<Rest des Namens> /config/node.db && rm -f /config/node.db-wal /config/node.db-shm'
    docker compose up -d

Die Sicherungen selbst sind davon nicht betroffen.

**Agenten:** neues Paket über das alte installieren.

## 6. Node ersetzen

Für ein neues Gerät, auch ein anderes Modell, etwa von einem PC auf einen Raspberry Pi. Diese Teile gehören zum Node:

| Was | Wo | Ohne diesen Teil |
|---|---|---|
| Konfiguration | „Einstellungen“ > „Konfiguration sichern“ | Node, Partner und alle Geräte neu einrichten |
| WireGuard-Schlüssel | nicht in der Konfigurationsdatei, siehe unten | neu koppeln |
| `eigene` | Datenträger | Sicherungen deiner Geräte schlagen fehl. Die Kopie beim Partner kommt **nicht** von selbst zurück |
| `gast` | Datenträger | nichts zu tun, der Partner überträgt alles neu |

**Vorsorge.** Konfigurationsdatei und Schlüssel jetzt schon holen und **nicht auf dem Node** aufbewahren. Den Schlüssel holst du mit

    sudo docker compose cp netz:/state/private.key ./private.key

Er ist nicht verschlüsselt: wie ein Passwort behandeln, nicht per E-Mail verschicken. Nach einer neuen Kopplung beides neu sichern.

### Umzug auf ein neues Gerät

`/mnt/backup` ist der Ordner, in dem der Datenträger eingehängt ist.

1. **Alter Node:** Beides wie oben holen. Warten, bis keine Sicherung läuft, dann `docker compose stop`. Ab jetzt darf der alte Node nicht mehr starten, solange der neue läuft: Beide hätten denselben Schlüssel und denselben DNS-Namen.
2. **Neuer Node:** Datenträger einhängen und wie in [Abschnitt 1](#1-node-einrichten) `install.sh` ausführen, den Assistenten aber nicht beginnen. Danach `docker compose stop`.
3. **Sicherungen übernehmen**, eine von zwei Möglichkeiten:
   - **Alter Datenträger:** Der Ordner mit `eigene` und `gast` muss `/mnt/backup/tandembackup` heißen, sonst in `.env` `TB_SPEICHER` anpassen.
   - **Neuer, leerer Datenträger:** den Ordner `eigene` vom alten Speicherort nach `/mnt/backup/tandembackup/eigene` kopieren, zum Beispiel mit `sudo rsync -a`. Dann `sudo chown -R 10001:10001 /mnt/backup/tandembackup`. `gast` darf fehlen.
4. **Schlüssel und Konfiguration einspielen.** Der Schlüssel muss `root` gehören, sonst kann ihn der Container nicht lesen:

        sudo chown root:root private.key
        sudo docker compose cp ./private.key netz:/state/private.key
        read -rs TB_KONFIG_PASSWORT && export TB_KONFIG_PASSWORT
        docker compose run --rm --no-deps -T -e TB_KONFIG_PASSWORT node konfig-laden < tandembackup-konfiguration.age
        docker compose up -d
5. **Nur bei einem leeren Datenträger** diesen anmelden. Vorher schreibt der Node nichts darauf:

        docker compose exec node node api POST /api/speicher
6. Portfreigabe im Router auf das neue Gerät umstellen. Hat es eine andere Adresse im Heimnetz, auch das interne DNS anpassen. Danach `docker compose exec node node diagnose`.
7. Auf einem Gerät eine Sicherung starten. Dann die Dateien `private.key` und `tandembackup-konfiguration.age` vom neuen Node löschen, die sichere Ablage behalten.

**Bei einem leeren Datenträger** überträgt der Partner seine Kopie von selbst neu, das beginnt nach höchstens einer Minute. Behalte die alte Platte, bis das fertig ist, und beachte:
- Die Oberfläche **des Partners** zeigt seine Sicherungen in dieser Zeit weiter als „beim Partner“ an, obwohl sie dort noch fehlen. Sicher ist es erst, wenn bei ihm die Weiterleitung fertig ist und im Verwaltungsgerät „Test-Wiederherstellung“ gelingt.
- Der neue Node zählt den Platz für den Partner vorübergehend doppelt, bis er das nächste Mal dessen Kopie aufräumt. Meldet er deshalb, das Kontingent sei erschöpft, erhöhe „Platz für den Partner“.

### Schlüssel oder Konfiguration verloren

- **Nur der Schlüssel fehlt:** Konfiguration einspielen, dann unter „Partner“ neu koppeln. Geräte und Sicherungen bleiben erhalten, nichts wird doppelt übertragen.
- **Die Konfiguration fehlt:** Node neu einrichten, neu koppeln und alle Geräte neu anmelden. Die Sicherungen auf der Platte bleiben mit `restic` lesbar.
- **Auch `eigene` ist weg:** Die Kopie beim Partner liegt dort im Ordner `gast`. Von dessen Datenträger nach `eigene` kopieren, Rechte wie in Schritt 3 setzen.

**Entfernen:** `docker compose stop && docker compose run --rm netz aufraeumen && docker compose down`. Ohne `aufraeumen` bleibt die Tabelle `inet tandembackup` bis zum Neustart des Hosts bestehen.

## 7. Hilfe bei Problemen

**Protokoll:** Am Node steht unter „Protokoll“, welches Gerät wann gesichert oder wiederhergestellt hat, wann die Kopie beim Partner aktualisiert wurde und wer sich angemeldet oder etwas geändert hat. Ausführlicher ist das Protokoll am Gerät, mit Pfaden und einzelnen VMs: unter Windows auf der Seite „Protokoll“, sonst mit `sudo tandembackup-agent protokoll`. Es bleibt auf dem Gerät.

| Anzeichen | Abhilfe |
|---|---|
| Irgendetwas stimmt nicht | `docker compose exec node node diagnose` prüft alles und nennt den nächsten Schritt. |
| Passwort der Oberfläche vergessen | `docker compose exec node node passwort-zuruecksetzen`, dann `docker compose restart node`. Der neue Einmalcode steht im Log. |
| Kein Tunnel | Portfreigabe an einem der beiden Standorte prüfen: UDP, IPv6. Eine eigene Firewall auf dem Host muss den Port ebenfalls erlauben. |
| „Datenträger nicht eingehängt“ | Kabel prüfen, `sudo mount -a`, dann `docker compose restart node`. |
| Agent findet den Node nicht | Beim Koppeln die IP-Adresse des Nodes angeben. |
| Aufräumen brach ab | Meldung lesen. Bei auffälligen Snapshots erst alle Geräte prüfen, dann im Verwaltungsgerät freigeben. |
