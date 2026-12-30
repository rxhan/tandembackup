#!/bin/sh
# Prüft die Voraussetzungen und startet den Node.
#   sudo ./install.sh /mnt/backup              prüfen, .env anlegen, starten
#   sudo ./install.sh /mnt/backup --pruefen    nur prüfen, nichts verändern
#   --trotzdem   Systemdatenträger oder SD-Karte als Speicherort erlauben
# Verändert auf dem Host: den Unterordner "tandembackup" am Speicherort, die Datei .env
# in diesem Ordner und die beiden Container. Firewall-Regeln fasst es nicht an.
set -eu
cd "$(dirname "$0")"
ziel= nur= trotzdem=
for a in "$@"; do case $a in
	--pruefen) nur=1 ;; --trotzdem) trotzdem=1 ;; -*) echo "Unbekannt: $a"; exit 2 ;; *) ziel=$a ;;
esac; done
[ -n "$ziel" ] || { sed -n '2,5s/^# *//p' "$0"; exit 2; }
fehler=0
gut() { echo "  [OK]      $*"; }
warn() { echo "  [ACHTUNG] $*"; }
schlecht() { echo "  [FEHLT]   $*"; fehler=1; }

echo "Voraussetzungen:"
[ "$(id -u)" = 0 ] || schlecht "Bitte mit sudo starten."
case $(uname -m) in x86_64 | aarch64) gut "64-Bit-System ($(uname -m))" ;; *) schlecht "Nur 64-Bit-Systeme. Auf dem Raspberry Pi bitte Raspberry Pi OS (64-bit) installieren." ;; esac
if docker compose version >/dev/null 2>&1 && docker info >/dev/null 2>&1; then gut "Docker mit Compose"; else schlecht "Docker mit Compose-Plugin fehlt oder läuft nicht. Anleitung: https://docs.docker.com/engine/install/debian/"; fi
if [ -d /sys/module/wireguard ] || modprobe -n wireguard 2>/dev/null; then gut "WireGuard im Kernel"; else schlecht "Der Kernel kennt WireGuard nicht. Bitte das System aktualisieren und neu starten."; fi

if [ "$(timedatectl show -p NTPSynchronized --value 2>/dev/null)" = yes ]; then gut "Uhrzeit abgeglichen"; else warn "Die Uhrzeit ist nicht abgeglichen. Einschalten: sudo timedatectl set-ntp true"; fi

schnitt=$(ip -6 route show default 2>/dev/null | sed -n 's/.* dev \([^ ]*\).*/\1/p' | head -n 1)
adressen=$(ip -6 addr show dev "${schnitt:-lo}" scope global 2>/dev/null | grep 'inet6 [23]' || true)
if [ -z "$adressen" ]; then schlecht "Keine öffentliche IPv6-Adresse. Im Router IPv6 einschalten (FRITZ!Box: Internet > Zugangsdaten > IPv6)."
elif [ -z "$(echo "$adressen" | grep -v temporary)" ]; then warn "Nur wechselnde IPv6-Adressen (Privacy Extensions). Die Portfreigabe braucht eine feste: sudo sysctl -w net.ipv6.conf.$schnitt.use_tempaddr=0"
else gut "Öffentliche IPv6-Adresse an $schnitt"; fi

port=$(sed -n 's/^TB_WEB_PORT=//p' .env 2>/dev/null || true); port=${port:-8443}
if [ ! -e .env ] && grep -qi ":$(printf %04X "$port") [0:]* 0A" /proc/net/tcp /proc/net/tcp6 2>/dev/null; then schlecht "Port $port ist belegt. In .env.example bei TB_WEB_PORT einen anderen eintragen."; else gut "Port $port für die Weboberfläche"; fi

if [ ! -d "$ziel" ]; then schlecht "Den Ordner $ziel gibt es nicht. Bitte den Datenträger einhängen."
else
	ziel=$(realpath "$ziel"); quelle=$(findmnt -n -o SOURCE -T "$ziel"); art=$(findmnt -n -o FSTYPE -T "$ziel")
	case $art in ext4 | xfs | btrfs | zfs | overlay) gut "Dateisystem $art" ;; vfat | exfat | ntfs* | fuseblk) schlecht "$ziel hat das Dateisystem $art. Nötig ist zum Beispiel ext4." ;; *) warn "Dateisystem $art ist nicht erprobt. Empfohlen ist ext4." ;; esac
	grund=
	[ "$(stat -c %d "$ziel")" != "$(stat -c %d /)" ] || grund="$ziel liegt auf dem Systemdatenträger. Vermutlich ist die Backup-Platte nicht eingehängt."
	case $quelle in *mmcblk*) grund="$ziel liegt auf einer SD-Karte. Sie verschleißt schnell." ;; esac
	if [ -z "$grund" ]; then
		gut "Eigener Datenträger ($quelle), $(df -h --output=avail "$ziel" | tail -n 1 | tr -d ' ') frei"
		grep -Eq "^[^#].*[[:space:]]$(findmnt -n -o TARGET -T "$ziel")[[:space:]]" /etc/fstab 2>/dev/null || warn "Der Datenträger steht nicht in /etc/fstab. Nach einem Neustart fehlt er dann."
	elif [ -n "$trotzdem" ]; then warn "$grund"
	else schlecht "$grund Mit --trotzdem lässt es sich erzwingen."; fi
fi
[ $fehler = 0 ] || { echo "Bitte zuerst die Punkte mit [FEHLT] beheben. Es wurde nichts verändert."; exit 1; }
[ -z "$nur" ] || exit 0

if [ -e .env ]; then echo "Die vorhandene Datei .env bleibt unverändert."
else
	(umask 077; sed "s|^TB_SPEICHER=.*|TB_SPEICHER=$ziel/tandembackup|" .env.example >.env)
	mkdir -p "$ziel/tandembackup"; chown 10001:10001 "$ziel/tandembackup"; chmod 700 "$ziel/tandembackup"
fi
docker compose up -d
echo "Warte auf den Start …"
i=0; until docker compose exec -T node node gesund >/dev/null 2>&1; do i=$((i + 1)); [ $i -lt 60 ] || { docker compose logs --tail 20; echo "Der Node startet nicht."; exit 1; }; sleep 1; done
ip4=$(ip -4 route get 192.0.2.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p')
echo; echo "Fertig. Im Browser öffnen: https://${ip4:-<Adresse dieses Geräts>}:$port"
echo "Der Browser warnt beim ersten Mal, weil es noch kein Zertifikat gibt."
code=$(docker compose logs --no-log-prefix node 2>/dev/null | sed -n 's/.*Einmalcode ein: *//p' | tail -n 1)
[ -z "$code" ] || echo "Einmalcode: $code"
