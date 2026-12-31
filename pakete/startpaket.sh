#!/bin/sh
# Aufruf: startpaket.sh <Ordner> <Version>. Packt, was ein Node zum Start braucht: compose.yaml, .env.example, install.sh.
set -eu
aus=$(realpath "$1"); cd "$(dirname "$0")/.."
t=$(mktemp -d); trap 'rm -rf "$t"' EXIT; mkdir "$t/tandembackup"; cp compose.yaml .env.example install.sh LICENSE "$t/tandembackup/"
# "latest" gibt es nur bei stabilen Versionen. Vorabversionen legen sich deshalb selbst fest.
case $2 in *-*) sed -i "s/^#TB_VERSION=.*/TB_VERSION=$2/" "$t/tandembackup/.env.example"; grep -qx "TB_VERSION=$2" "$t/tandembackup/.env.example" ;; esac
tar czf "$aus/tandembackup-node.tar.gz" --owner 0 --group 0 -C "$t" tandembackup
