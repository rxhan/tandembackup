#!/bin/sh
# Packt, was ein Node zum Start braucht: compose.yaml, .env.example, install.sh.
set -eu
aus=$(realpath "$1"); cd "$(dirname "$0")/.."
tar czf "$aus/bruderbackup-node.tar.gz" --owner 0 --group 0 --transform 's|^|bruderbackup/|' compose.yaml .env.example install.sh LICENSE
