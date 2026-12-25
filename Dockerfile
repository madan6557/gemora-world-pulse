FROM golang:1.25-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/worldpulse ./cmd/worldpulse

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -g 10001 -S app && adduser -u 10001 -G app -S -H app && \
    mkdir -p /app/worldpacks /data/parquet && chown -R 10001:10001 /app /data
WORKDIR /app
COPY --from=builder /out/worldpulse /usr/local/bin/worldpulse
COPY --chown=10001:10001 worldpacks ./worldpacks
USER 10001:10001
ENV PORT=8080 \
    GOMEMLIMIT=192MiB \
    WORLDPULSE_WORLD=/app/worldpacks/gemora \
    WORLDPULSE_DB=/data/worldpulse.db \
    WORLDPULSE_PARQUET_OUT=/data/parquet \
    WORLDPULSE_KEEP_DAILY=364
EXPOSE 8080
# HIVE sets http_proxy, and BusyBox wget would send this local check through it.
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -Y off -qO- "http://127.0.0.1:${PORT}/healthz" >/dev/null || exit 1
CMD ["worldpulse", "serve"]
