# syntax=docker/dockerfile:1
FROM golang:1.26-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS bau
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY test/integration/fakes test/integration/fakes
RUN CGO_ENABLED=0 go build -o /out/fakes ./test/integration/fakes
COPY cmd/agent cmd/agent
COPY internal internal
COPY web web
RUN CGO_ENABLED=0 go build -o /out/bruderbackup-agent ./cmd/agent
RUN wget -qO /r.bz2 https://github.com/restic/restic/releases/download/v0.20.0/restic_0.20.0_linux_amd64.bz2 \
 && echo "0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7  /r.bz2" | sha256sum -c - && bunzip2 -c /r.bz2 >/out/restic && chmod 755 /out/restic

FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS fakes
COPY --from=bau /out/fakes /fakes
ENTRYPOINT ["/fakes"]

FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS werkzeug
RUN apk add --no-cache curl iproute2 nmap socat wireguard-tools-wg
CMD ["sleep", "3600"]

# Ein zu sicherndes Gerät mit Agent
FROM werkzeug AS geraet
RUN apk add --no-cache jq openssl sqlite
COPY --from=bau /out/bruderbackup-agent /out/restic /usr/local/bin/
