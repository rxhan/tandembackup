# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS web
WORKDIR /web/quelle
COPY web/quelle/package.json web/quelle/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web/quelle ./
RUN mkdir -p ../dist ../agent/dist && npx tsc --noEmit && node bau.mjs

FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS bau
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,id=bb-gomod,target=/go/pkg/mod go mod download
COPY cmd cmd
COPY internal internal
COPY web web
COPY --from=web /web/dist web/dist
COPY --from=web /web/agent/dist web/agent/dist
ARG TARGETOS TARGETARCH VERSION=dev
RUN --mount=type=cache,id=bb-gomod,target=/go/pkg/mod --mount=type=cache,id=bb-gobuild,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/ ./cmd/...

# Nur für Tests und Pakete: das fertige Agent-Programm
FROM scratch AS agent
COPY --from=bau /out/agent /bruderbackup-agent

FROM --platform=$BUILDPLATFORM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS acme
ARG ACME_VERSION=3.1.8 ACME_SHA256=86aaff8ad8b4fd1c93a3fd376d2f7a90640d904fd84ccb28fdb60bdd72a1a3a7
RUN wget -qO /a.tgz "https://github.com/acmesh-official/acme.sh/archive/refs/tags/$ACME_VERSION.tar.gz" \
 && echo "$ACME_SHA256  /a.tgz" | sha256sum -c - \
 && mkdir -p /opt/acme.sh/dnsapi && tar xzf /a.tgz -C /tmp \
 && cd "/tmp/acme.sh-$ACME_VERSION" && cp acme.sh LICENSE.md /opt/acme.sh/ && cp dnsapi/dns_ionos.sh /opt/acme.sh/dnsapi/ \
 && chmod 755 /opt/acme.sh/acme.sh

FROM --platform=$BUILDPLATFORM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS restserver
ARG TARGETARCH REST_VERSION=0.15.0
ARG REST_SHA256_amd64=822e3d7211077305ec358a8c6548ef46307ae53f71bc6a4a6da72ac53e35e007
ARG REST_SHA256_arm64=1ed250ee1cc6229ca0d22085616292233d9714d4820bf5e4c37e1b29fc4de8ea
RUN case "$TARGETARCH" in amd64) S=$REST_SHA256_amd64 ;; arm64) S=$REST_SHA256_arm64 ;; *) echo "nicht unterstützt: $TARGETARCH"; exit 1 ;; esac \
 && N="rest-server_${REST_VERSION}_linux_$TARGETARCH" \
 && wget -qO /r.tgz "https://github.com/restic/rest-server/releases/download/v$REST_VERSION/$N.tar.gz" \
 && echo "$S  /r.tgz" | sha256sum -c - && mkdir /out && tar xzf /r.tgz -C /out --strip-components 1

FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS netz
RUN apk add --no-cache iproute2-minimal nftables wireguard-tools-wg \
 && mkdir -p /run/bb /state && chown 0:10001 /run/bb && chmod 770 /run/bb && chmod 700 /state
COPY --from=bau /out/netz /usr/local/bin/netz
USER 0:10001
ENTRYPOINT ["netz"]
HEALTHCHECK --interval=30s --timeout=6s --start-period=20s --start-interval=1s CMD ["netz", "gesund"]

FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS node
RUN apk add --no-cache ca-certificates curl openssl tzdata \
 && adduser -D -H -u 10001 bb && mkdir -p /run/bb /config && chown 0:10001 /run/bb && chmod 770 /run/bb \
 && mkdir /daten && chown 10001:10001 /config /daten && chmod 700 /config /daten
COPY --from=acme /opt/acme.sh /opt/acme.sh
COPY --from=restserver /out/rest-server /usr/local/bin/rest-server
COPY --from=restserver /out/LICENSE /usr/share/licenses/rest-server/LICENSE
COPY --from=bau /out/node /usr/local/bin/node
USER 10001:10001
ENV HOME=/tmp
ENTRYPOINT ["node"]
HEALTHCHECK --interval=30s --timeout=6s --start-period=20s --start-interval=1s CMD ["node", "gesund"]
