# TandemBackup

*[Deutsche Version](README.md)*

Two households back up their devices at home and keep an encrypted copy for each other. If one home burns down, the other still has everything, without being able to read any of it. The two households are called backup partners here.

> **Beta.** Tested automatically with two nodes in containers. On real devices, so far two nodes with Debian 13 (amd64) on the same home network and the backup of one Windows computer have been run. Raspberry Pi, Proxmox VE, Android and two separate sites have not been tried yet, see [manual tests](docs/MANUELLE-TESTS.md) (German). Please do not rely on it as your only backup yet.

![Overview with devices, traffic and disk space](docs/bilder/uebersicht.png)
*Sample data. The interface is available in German and English.*

## How it works

1. Every device encrypts its own data and backs up to its own node, a small computer at home.
2. The node transfers new data to the partner's node through a WireGuard tunnel.
3. The password exists only on the devices and on the printed emergency sheet. No node knows it.

Data is stored in the format of [restic](https://restic.net). In an emergency, one of the two disks, the emergency sheet and the ordinary `restic` program are enough. This software is not needed for that.

## What you need

- Per household: a Raspberry Pi 4/5 (64-bit) or a computer with Debian 13, plus Docker and a hard disk or SSD with ext4
- Public IPv6 at both sites, and the option to open a UDP port at one of them at least
- One domain at IONOS per household

## Quick start

```sh
curl -fsSL https://github.com/rxhan/tandembackup/releases/download/v0.1.0-beta.1/tandembackup-node.tar.gz | tar xz
sudo tandembackup/install.sh /mnt/backup
```

The script checks the requirements, starts the node and shows its address and a one-time code. The setup assistant in the browser explains the rest. The detailed [manual](docs/HANDBUCH.md) is in German only for now.

On Windows, TandemBackup sits in the notification area. Its window only opens after the Windows permission prompt:

| Overview | Restoring files |
|---|---|
| ![Windows program, overview](docs/bilder/windows-uebersicht.png) | ![Windows program, restore](docs/bilder/windows-wiederherstellen.png) |

*Sample data, captured under Wine. Window frame and font look slightly different on Windows 10 and 11. The program is available in German and English.*

## Honest limits

- **Without the password everything is lost.** Nobody can reset it.
- Devices sharing a repository can read each other's data. Choose "Separate repository" if you do not want that.
- A compromised admin device can sign a wrong deletion list. Both nodes therefore keep a fallback state before each clean-up, 14 days by default.
- If two devices back up the same new data at the same time, it takes up space twice until the next clean-up.
- Proxmox VE: without Proxmox Backup Server every VM is read completely for each backup.
- Android: without root, app-internal data such as chat histories is missing.
- IONOS is the only DNS provider, two sites only, no macOS agent.
- The installers are not signed with a Windows certificate, so Windows shows a warning.

## Memory use

In the integration test on an amd64 computer, the programs in both containers used about 30 MB together, with a peak of about 130 MB including file cache. Figures from a Raspberry Pi are still missing.

## Privacy

No telemetry. The node asks GitHub once a day for a new version. You can switch this off in the settings.

License: [Apache-2.0](LICENSE). Images and packages contain separate programs under their own licenses, including restic and rest-server (BSD-2-Clause), acme.sh (GPL-3.0), wireguard-tools, nftables and iproute2 (GPL-2.0).
