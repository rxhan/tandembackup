# syntax=docker/dockerfile:1
FROM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS bau
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,id=tb-gomod,target=/go/pkg/mod go mod download
COPY test/integration/fakes test/integration/fakes
RUN --mount=type=cache,id=tb-gomod,target=/go/pkg/mod --mount=type=cache,id=tb-gobuild,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -o /out/fakes ./test/integration/fakes
RUN wget -qO /r.bz2 https://github.com/restic/restic/releases/download/v0.20.0/restic_0.20.0_linux_amd64.bz2 \
 && echo "0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7  /r.bz2" | sha256sum -c - && bunzip2 -c /r.bz2 >/out/restic && chmod 755 /out/restic

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS fakes
COPY --from=bau /out/fakes /fakes
ENTRYPOINT ["/fakes"]

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS werkzeug
RUN apk add --no-cache curl iproute2 nmap socat wireguard-tools-wg
CMD ["sleep", "3600"]

# Ein zu sicherndes Gerät mit Agent
FROM werkzeug AS geraet
RUN apk add --no-cache jq openssl sqlite
COPY --from=tandembackup-agent:dev /tandembackup-agent /usr/local/bin/
COPY --from=bau /out/restic /usr/local/bin/

# Echter Browser für die Oberflächen
FROM node:26-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33 AS browser
RUN apk add --no-cache chromium font-dejavu
WORKDIR /b
COPY test/integration/browser/package.json test/integration/browser/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
CMD ["sleep", "3600"]

# Führt das Windows-Programm unter Mono aus, mit dem Linux-Agent als Gegenstelle.
FROM debian:13-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS fenster
RUN apt-get update && apt-get install -y --no-install-recommends mono-mcs libmono-system-windows-forms4.0-cil libmono-system-web-extensions4.0-cil libmono-system-drawing4.0-cil xvfb xauth fonts-dejavu-core ca-certificates && rm -rf /var/lib/apt/lists/*
COPY --from=tandembackup-gui:dev /TandemBackup.exe /w/
COPY --from=tandembackup-agent:dev /tandembackup-agent /usr/local/bin/
COPY --from=bau /out/restic /usr/local/bin/
COPY test/integration/fenster.cs /w/
RUN cd /w && mcs -out:Pruefung.exe -r:TandemBackup.exe,System.Windows.Forms.dll,System.Drawing.dll fenster.cs
CMD ["sleep", "3600"]
