# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM node:26-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33 AS web
WORKDIR /web/quelle
COPY web/quelle/package.json web/quelle/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web/quelle ./
RUN mkdir -p ../dist && npx tsc --noEmit && node bau.mjs

FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS quelle
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,id=tb-gomod,target=/go/pkg/mod go mod download
COPY cmd cmd
COPY internal internal
COPY web web
COPY --from=web /web/dist web/dist

FROM quelle AS bau
ARG TARGETOS TARGETARCH VERSION=dev
# Nur Release-Images fragen nach neuen Versionen.
ARG UPDATE_URL=
RUN --mount=type=cache,id=tb-gomod,target=/go/pkg/mod --mount=type=cache,id=tb-gobuild,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION -X tandembackup/internal/knoten.UpdateURL=$UPDATE_URL" -o /out/ ./cmd/...

# Nur für Tests und Pakete: das fertige Agent-Programm
FROM scratch AS agent
COPY --from=bau /out/agent /tandembackup-agent

# Installationspakete: docker build --target pakete --build-arg VERSION=1.2.3 -o ausgabe .
FROM quelle AS agenten
ARG VERSION=dev
RUN --mount=type=cache,id=tb-gomod,target=/go/pkg/mod --mount=type=cache,id=tb-gobuild,target=/root/.cache/go-build \
    for z in linux/amd64 linux/arm64 windows/amd64; do CGO_ENABLED=0 GOOS=${z%/*} GOARCH=${z#*/} \
      go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "/out/${z%/*}_${z#*/}/" ./cmd/agent || exit 1; done
ARG RESTIC=0.20.0
RUN cd /tmp && lade() { wget -qO "$1" "https://github.com/restic/restic/releases/download/v$RESTIC/$1" && echo "$2  $1" | sha256sum -c -; } \
 && lade "restic_${RESTIC}_linux_amd64.bz2" 0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7 \
 && lade "restic_${RESTIC}_linux_arm64.bz2" 1188daded239bccb5952a01d2ad33e77a0d3dc34f9d9fc1e7fdda618d44938ef \
 && lade "restic_${RESTIC}_windows_amd64.zip" bba9061c3dce081701ab353ec8cb73a78be73b71a538aad560f2d1067602b7fe \
 && for a in amd64 arm64; do bunzip2 -c "restic_${RESTIC}_linux_$a.bz2" >"/out/linux_$a/restic" || exit 1; done \
 && unzip -q "restic_${RESTIC}_windows_amd64.zip" && mv "restic_${RESTIC}_windows_amd64.exe" /out/windows_amd64/restic.exe && rm restic_*

FROM --platform=$BUILDPLATFORM debian:13-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS pakete-bau
RUN apt-get update && apt-get install -y --no-install-recommends nsis mono-mcs libmono-system-windows-forms4.0-cil libmono-system-web-extensions4.0-cil && rm -rf /var/lib/apt/lists/*
COPY --from=agenten /out /ein
COPY LICENSE /ein/LICENSE
COPY pakete/LICENSE.restic /ein/
COPY pakete /pakete
COPY web/quelle/en.json /ein/en.json
WORKDIR /pakete
ARG VERSION=dev
RUN VERSION=$VERSION sh bauen.sh

# Nur für Tests: das Windows-Programm allein
FROM scratch AS gui
COPY --from=pakete-bau /ein/windows_amd64/TandemBackup.exe /

FROM scratch AS pakete
COPY --from=pakete-bau /aus /

# Was der Node ausliefert. Der Release-Ablauf ersetzt diese Stufe durch die schon
# signierten Dateien samt Herkunftsnachweis: --build-context download=<ordner>
FROM scratch AS download
COPY --from=pakete-bau /download /

FROM --platform=$BUILDPLATFORM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS acme
ARG ACME_VERSION=3.1.8 ACME_SHA256=86aaff8ad8b4fd1c93a3fd376d2f7a90640d904fd84ccb28fdb60bdd72a1a3a7
RUN wget -qO /a.tgz "https://github.com/acmesh-official/acme.sh/archive/refs/tags/$ACME_VERSION.tar.gz" \
 && echo "$ACME_SHA256  /a.tgz" | sha256sum -c - \
 && mkdir -p /opt/acme.sh/dnsapi && tar xzf /a.tgz -C /tmp \
 && cd "/tmp/acme.sh-$ACME_VERSION" && cp acme.sh LICENSE.md /opt/acme.sh/ && cp dnsapi/dns_ionos.sh /opt/acme.sh/dnsapi/ \
 && chmod 755 /opt/acme.sh/acme.sh

FROM --platform=$BUILDPLATFORM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS restserver
ARG TARGETARCH REST_VERSION=0.15.0
ARG REST_SHA256_amd64=822e3d7211077305ec358a8c6548ef46307ae53f71bc6a4a6da72ac53e35e007
ARG REST_SHA256_arm64=1ed250ee1cc6229ca0d22085616292233d9714d4820bf5e4c37e1b29fc4de8ea
RUN case "$TARGETARCH" in amd64) S=$REST_SHA256_amd64 ;; arm64) S=$REST_SHA256_arm64 ;; *) echo "nicht unterstützt: $TARGETARCH"; exit 1 ;; esac \
 && N="rest-server_${REST_VERSION}_linux_$TARGETARCH" \
 && wget -qO /r.tgz "https://github.com/restic/rest-server/releases/download/v$REST_VERSION/$N.tar.gz" \
 && echo "$S  /r.tgz" | sha256sum -c - && mkdir /out && tar xzf /r.tgz -C /out --strip-components 1

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS netz
RUN apk add --no-cache iproute2-minimal nftables wireguard-tools-wg \
 && mkdir -p /run/tb /state && chown 0:10001 /run/tb && chmod 770 /run/tb && chmod 700 /state
COPY --from=bau /out/netz /usr/local/bin/netz
USER 0:10001
ENTRYPOINT ["netz"]
HEALTHCHECK --interval=30s --timeout=6s --start-period=20s --start-interval=1s CMD ["netz", "gesund"]

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS node
RUN apk add --no-cache ca-certificates curl openssl tzdata \
 && adduser -D -H -u 10001 tb && mkdir -p /run/tb /config && chown 0:10001 /run/tb && chmod 770 /run/tb \
 && mkdir /daten && chown 10001:10001 /config /daten && chmod 700 /config /daten
COPY --from=acme /opt/acme.sh /opt/acme.sh
COPY --from=restserver /out/rest-server /usr/local/bin/rest-server
COPY --from=restserver /out/LICENSE /usr/share/licenses/rest-server/LICENSE
COPY --from=bau /out/node /usr/local/bin/node
COPY --from=download / /usr/share/tandembackup/pakete
USER 10001:10001
ENV HOME=/tmp
ENTRYPOINT ["node"]
HEALTHCHECK --interval=30s --timeout=6s --start-period=20s --start-interval=1s CMD ["node", "gesund"]
