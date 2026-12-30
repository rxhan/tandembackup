#!/bin/sh
# Läuft im Docker-Build: erzeugt aus /ein die Pakete in /aus.
set -eu
V=$(echo "${VERSION#v}" | sed 's/^[^0-9].*$/0.0.0~&/')
umask 022; mkdir -p /aus
for a in amd64 arm64; do
	w=/tmp/$a; d=$w/usr/share/doc/bruderbackup-agent
	mkdir -p $w/DEBIAN $w/usr/bin $w/usr/lib/bruderbackup-agent $w/usr/lib/systemd/system $d
	install -m 755 /ein/linux_$a/agent $w/usr/bin/bruderbackup-agent
	install -m 755 /ein/linux_$a/restic $w/usr/lib/bruderbackup-agent/restic
	install -m 644 linux/bruderbackup-agent.service $w/usr/lib/systemd/system/
	install -m 644 /ein/LICENSE $d/copyright; install -m 644 /ein/LICENSE.restic $d/
	for s in postinst prerm postrm; do install -m 755 linux/$s $w/DEBIAN/$s; done
	cat >$w/DEBIAN/control <<-C
		Package: bruderbackup-agent
		Version: $V
		Architecture: $a
		Maintainer: BruderBackup <rxhan@users.noreply.github.com>
		Installed-Size: $(du -sk $w/usr | cut -f1)
		Section: admin
		Priority: optional
		Homepage: https://github.com/rxhan/tandembackup
		Description: Sichert dieses Gerät verschlüsselt auf den eigenen Backup-Node
		 Der Agent verschlüsselt mit restic auf dem Gerät und verbindet sich nur
		 nach außen. Bedient wird er über eine Oberfläche auf localhost.
	C
	dpkg-deb --root-owner-group --build $w /aus/bruderbackup-agent_${V}_$a.deb
	t=/tmp/tar/bruderbackup-agent_${V}_linux_$a; mkdir -p $t
	cp $w/usr/bin/bruderbackup-agent $w/usr/lib/bruderbackup-agent/restic linux/bruderbackup-agent.service /ein/LICENSE /ein/LICENSE.restic $t/
	tar czf /aus/$(basename $t).tar.gz --owner 0 --group 0 -C /tmp/tar $(basename $t)
done
cp windows/* /ein/windows_amd64/; cp /ein/LICENSE /ein/LICENSE.restic /ein/windows_amd64/
cd /ein/windows_amd64; makensis -V2 -DVERSION="$V" -DAUSGABE=/aus/bruderbackup-agent-setup.exe setup.nsi
cd /aus; sha256sum * >SHA256SUMS
