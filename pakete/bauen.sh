#!/bin/sh
# Läuft im Docker-Build: erzeugt aus /ein die Pakete in /aus.
set -eu
V=$(echo "${VERSION#v}" | sed 's/^[^0-9].*$/0.0.0-&/')
N=$V # für Dateinamen
V=$(echo "$V" | sed 's/-/~/') # So gilt 1.0.0~beta.1 für apt als älter als 1.0.0
umask 022; mkdir -p /aus
for a in amd64 arm64; do
	w=/tmp/$a; d=$w/usr/share/doc/tandembackup-agent
	mkdir -p $w/DEBIAN $w/usr/bin $w/usr/lib/tandembackup-agent $w/usr/lib/systemd/system $d
	install -m 755 /ein/linux_$a/agent $w/usr/bin/tandembackup-agent
	install -m 755 /ein/linux_$a/restic $w/usr/lib/tandembackup-agent/restic
	install -m 644 linux/tandembackup-agent.service $w/usr/lib/systemd/system/
	install -m 644 /ein/LICENSE $d/copyright; install -m 644 /ein/LICENSE.restic $d/
	for s in postinst prerm postrm; do install -m 755 linux/$s $w/DEBIAN/$s; done
	cat >$w/DEBIAN/control <<-C
		Package: tandembackup-agent
		Version: $V
		Architecture: $a
		Maintainer: TandemBackup <rxhan@users.noreply.github.com>
		Installed-Size: $(du -sk $w/usr | cut -f1)
		Section: admin
		Priority: optional
		Homepage: https://github.com/rxhan/tandembackup
		Description: Sichert dieses Gerät verschlüsselt auf den eigenen Backup-Node
		 Der Agent verschlüsselt mit restic auf dem Gerät und verbindet sich nur
		 nach außen. Bedient wird er über die Kommandozeile.
	C
	dpkg-deb --root-owner-group --build $w /aus/tandembackup-agent_${N}_$a.deb
	t=/tmp/tar/tandembackup-agent_${N}_linux_$a; mkdir -p $t
	cp $w/usr/bin/tandembackup-agent $w/usr/lib/tandembackup-agent/restic linux/tandembackup-agent.service /ein/LICENSE /ein/LICENSE.restic $t/
	tar czf /aus/$(basename $t).tar.gz --owner 0 --group 0 -C /tmp/tar $(basename $t)
done
# Windows Forms und .NET Framework 4 gehören zu Windows 10 und 11, es kommt keine Laufzeit dazu.
z=$(echo "$V" | sed 's/[~+-].*//').0
echo "[assembly: System.Reflection.AssemblyVersion(\"$z\")] [assembly: System.Reflection.AssemblyFileVersion(\"$z\")]" >/tmp/version.cs
mcs -target:winexe -platform:anycpu -optimize+ -warnaserror+ -win32icon:windows/gui/tandembackup.ico -resource:/ein/en.json,en.json \
	-r:System.Windows.Forms.dll,System.Drawing.dll,System.Web.Extensions.dll -out:/ein/windows_amd64/TandemBackup.exe windows/gui/*.cs /tmp/version.cs
cp windows/setup.nsi /ein/windows_amd64/; cp windows/gui/tandembackup.ico /ein/windows_amd64/TandemBackup.ico; cp /ein/LICENSE /ein/LICENSE.restic /ein/windows_amd64/
cd /ein/windows_amd64; makensis -V2 -DVERSION="$V" -DAUSGABE=/aus/tandembackup-agent-setup.exe setup.nsi
cd /aus; sha256sum * >SHA256SUMS
# Dieselben Pakete liefert der Node unter /download/ aus, ohne Version im Namen.
mkdir -p /download; cp tandembackup-agent-setup.exe /download/
for a in amd64 arm64; do cp tandembackup-agent_*_$a.deb /download/tandembackup-agent_$a.deb; done
cd /download; sha256sum * >SHA256SUMS; echo "$N" >VERSION; chmod 644 *
