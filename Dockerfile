# syntax=docker/dockerfile:1
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X duebook/internal/api.version=$(cat VERSION)" -o /out/duebook ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata wget \
    && adduser -D -H -u 10001 ledger
COPY --from=build /out/duebook /usr/local/bin/duebook
COPY web /app/web
WORKDIR /app
ENV ADDR=:8080 \
    DB_PATH=/data/ledger.db \
    WEB_DIR=/app/web
RUN mkdir -p /data && chown -R ledger:ledger /data /app
USER ledger
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s \
    CMD wget -qO- http://127.0.0.1:8080/api/v1/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/duebook"]
