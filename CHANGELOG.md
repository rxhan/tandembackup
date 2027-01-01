# Changelog

Format nach [Keep a Changelog](https://keepachangelog.com/de/1.1.0/), Versionen nach [SemVer](https://semver.org/lang/de/).

## [Unveröffentlicht]

## [0.1.0-beta.7] – 2027-01-01
### Behoben
- Fehlen beim Partner Stände, die dort schon lagen, etwa nach einem Wechsel seiner Platte, zeigt der Node sie nicht mehr als „beim Partner“ an. Er warnt und überträgt sie neu.
- Nach einem Umzug auf einen leeren Datenträger zählt der Node den Platz für den Partner nicht mehr doppelt.
- „Konfiguration sichern“ weist darauf hin, dass der WireGuard-Schlüssel nicht enthalten ist, und zeigt den Befehl dafür.
- Handbuch, „Node ersetzen“: Die Konfigurationsdatei enthält den WireGuard-Schlüssel nicht. Neu beschrieben ist der vollständige Umzug, auch auf einen leeren Datenträger, und was bei verlorenem Schlüssel oder verlorenen Daten hilft.

## [0.1.0-beta.6] – 2027-01-01
### Geändert
- Derselbe Ordner steht in einem Sicherungsplan nur noch einmal. `tandembackup-agent einrichten` weist darauf hin, auch wenn ein Ordner schon in einem anderen enthalten ist.
### Behoben
- Ist ein Ordner im Sicherungsplan selbst ein symbolischer Link, wird jetzt auch sein Ziel gesichert. Bisher enthielt die Sicherung nur den Link, meldete aber Erfolg. Bestehende Pläne müssen nicht geändert werden.

## [0.1.0-beta.5] – 2026-12-31
### Neu
- Protokoll am Node: zeigt jetzt auch gelungene Sicherungen mit Menge und Dauer, Wiederherstellungen, die Übertragung zum Partner, Änderungen an Geräten und Einstellungen, Agent-Updates und Anmeldungen. Pfade und Dateinamen erfährt der Node weiterhin nicht.
- Protokoll am Gerät: bleibt nach einem Neustart erhalten und umfasst bis zu 1000 Einträge. Neu sind Menge und Dauer jeder Sicherung, jede VM einzeln, Beginn und Ergebnis von Wiederherstellungen, Änderungen an Plänen und Sicherungen, die auf den Node warten.
### Geändert
- Agent im Terminal: Bei einem falschen Aufruf steht jetzt da, welche Angabe fehlt und wie der Befehl lautet, statt der ganzen Hilfe. `tandembackup-agent BEFEHL --help` zeigt die Schreibweise und führt nichts aus.

## [0.1.0-beta.4] – 2026-12-31
### Geändert
- Proxmox VE: VM-Sicherungen werden vor dem Speichern sortiert. Unveränderte Daten einer VM brauchen dadurch bei der nächsten Sicherung kaum noch Platz. Die erste Sicherung nach dem Update speichert die VM noch einmal ganz.
### Behoben
- „Jetzt sichern“ startet keinen zweiten Lauf mehr, wenn derselbe Plan gerade fertig wird.

## [0.1.0-beta.3] – 2026-12-31
### Behoben
- Voller Datenträger: Der Agent bricht sofort ab, nennt die Ursache und versucht es nach Plan erst nach sechs Stunden erneut statt alle 30 Minuten.
- Jede fehlgeschlagene Sicherung steht im Verlauf, auch wenn sie sich wiederholt. Benachrichtigt wird höchstens einmal je Stunde.
- Diagnose und Übersicht warnen, wenn der Datenträger voll ist, und rechnen die Reserve von 1 GB ab.
- Daten abgebrochener Sicherungen warten bis zu einem Tag, bevor sie zum Partner übertragen werden.

## [0.1.0-beta.2] – 2026-12-31
### Neu
- Der Agent aktualisiert sich aus der eigenen Oberfläche oder mit `tandembackup-agent update`, auf Wunsch automatisch. Vor der Installation prüft das Gerät den signierten Herkunftsnachweis.
- Je Plan wählbar, ob eine verpasste Sicherung nachgeholt wird. Üblich ist ja, wie bisher.
### Behoben
- Windows: Ein Update ersetzt auch Programme, die gerade laufen, und kehrt bei einem Fehler zur bisherigen Version zurück.

## [0.1.0-beta.1] – 2026-12-31
Erste Beta. Bitte noch nicht als einzige Sicherung nutzen.

### Neu
- Verbindung zwischen zwei Nodes: WireGuard über IPv6, eigene nftables-Tabelle, Prüfung der Absenderadresse.
- DynDNS und Zertifikate über die IONOS-API, nur mit dem API-Key. Ein Zertifikat gilt immer nur für die genaue Adresse der Weboberfläche.
- Alle Angaben des Assistenten lassen sich später unter „Einstellungen“ ändern.
- Die Weboberfläche kann eine eigene Adresse haben, getrennt von der des Tunnels.
- Diagnosebefehl `node diagnose`.
- Sicherung mit restic auf den eigenen Node, geprüfte Weiterleitung zum Partner, Wartungsfenster mit signierter Löschliste und Rückfallstand.
- Weboberfläche auf Deutsch und Englisch mit Assistent, Übersicht, Verlauf und Einstellungen.
- Agent für Linux (deb), Windows (Installationsprogramm) und Proxmox VE mit Notfallblatt. Bedienung unter Linux und Proxmox VE vollständig über die Kommandozeile.
- Der Node liefert die Agent-Pakete für Windows und Linux selbst aus, zu finden unter „Geräte“.
- Windows: eigenes Programm mit Symbol im Infobereich statt lokaler Weboberfläche. Der Agent öffnet auf keinem System mehr einen Port.
- Zugang für Android-Handys mit ResticDroid.
- Benachrichtigungen per E-Mail und Gotify, zweiter Faktor, verschlüsselte Sicherung der Konfiguration.
- `install.sh` prüft die Voraussetzungen und startet den Node.
- Architektur und Prototyp der Weiterleitung ohne Schlüssel.
