# syntax=docker/dockerfile:1
FROM golang:1.26-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS bau
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY test/integration/fakes test/integration/fakes
RUN CGO_ENABLED=0 go build -o /out/fakes ./test/integration/fakes

FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS fakes
COPY --from=bau /out/fakes /fakes
ENTRYPOINT ["/fakes"]

FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS werkzeug
RUN apk add --no-cache curl iproute2 nmap socat wireguard-tools-wg
CMD ["sleep", "3600"]
