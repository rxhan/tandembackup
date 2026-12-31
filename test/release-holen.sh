#!/usr/bin/env bash
# Lädt das Release 0.1.0-beta.1 so in einen Ordner, wie ein Node es ausliefert. Für die Update-Tests.
set -euo pipefail
cp "$(dirname "$0")/../internal/herkunft/testdata/v0.1.0-beta.1.sigstore.json" "$1/tandembackup-agent.sigstore.json"; cd "$1"
U=https://github.com/rxhan/tandembackup/releases/download/v0.1.0-beta.1
hole() { curl -fsSL --retry 3 -o "$2" "$U/$1" && echo "$3  $2" | sha256sum -c --quiet; }
hole tandembackup-agent-setup.exe tandembackup-agent-setup.exe 0b1ae399b9005dfa23bf01edeb8cf7fe57e1849b530f5494e57ca6d66be1c71a
hole tandembackup-agent_0.1.0-beta.1_amd64.deb tandembackup-agent_amd64.deb ad8c0a9de03f695c8a68c6c071eb61fa5e4fdf9651bd8c1cbfd978566e072827
hole tandembackup-agent_0.1.0-beta.1_arm64.deb tandembackup-agent_arm64.deb dccf38b1c5db32ac3a18c9b059a34bf67cf8c91d586297fc7d26f1293319c787
echo 0.1.0-beta.1 >VERSION
