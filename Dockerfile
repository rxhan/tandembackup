# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS bau
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/ ./cmd/...

FROM --platform=$BUILDPLATFORM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS acme
ARG ACME_VERSION=3.1.8 ACME_SHA256=86aaff8ad8b4fd1c93a3fd376d2f7a90640d904fd84ccb28fdb60bdd72a1a3a7
RUN wget -qO /a.tgz "https://github.com/acmesh-official/acme.sh/archive/refs/tags/$ACME_VERSION.tar.gz" \
 && echo "$ACME_SHA256  /a.tgz" | sha256sum -c - \
 && mkdir -p /opt/acme.sh/dnsapi && tar xzf /a.tgz -C /tmp \
 && cd "/tmp/acme.sh-$ACME_VERSION" && cp acme.sh LICENSE.md /opt/acme.sh/ && cp dnsapi/dns_ionos.sh /opt/acme.sh/dnsapi/ \
 && chmod 755 /opt/acme.sh/acme.sh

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
 && chown 10001:10001 /config && chmod 700 /config
COPY --from=acme /opt/acme.sh /opt/acme.sh
COPY --from=bau /out/node /usr/local/bin/node
USER 10001:10001
ENV HOME=/tmp
ENTRYPOINT ["node"]
HEALTHCHECK --interval=30s --timeout=6s --start-period=20s --start-interval=1s CMD ["node", "gesund"]
