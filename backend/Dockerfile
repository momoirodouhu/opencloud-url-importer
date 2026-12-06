# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/url-importer ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 10001 importer \
    && mkdir -p /data \
    && chown importer:importer /data

COPY --from=builder /out/url-importer /usr/local/bin/url-importer

USER importer
VOLUME ["/data"]
EXPOSE 8080

ENV PORT=8080 \
    DATA_DIR=/data

ENTRYPOINT ["/usr/local/bin/url-importer"]
