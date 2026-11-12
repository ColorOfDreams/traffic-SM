# syntax=docker/dockerfile:1
# Build gps-replayer: phát lại CSV GPS vào Kafka. Build context là thư mục gốc repo.
FROM golang:1.26-alpine AS builder

WORKDIR /src
COPY services/location-service/go.mod services/location-service/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod,sharing=locked go mod download

COPY services/location-service ./
RUN --mount=type=cache,target=/go/pkg/mod,sharing=locked \
    --mount=type=cache,target=/root/.cache/go-build,sharing=locked \
    CGO_ENABLED=0 go build \
    -buildvcs=false \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/gps-replayer \
    ./cmd/gps-replayer

FROM alpine:3.23
RUN addgroup -S replayer && adduser -S replayer -G replayer
COPY --from=builder /out/gps-replayer /usr/local/bin/gps-replayer
USER replayer
ENTRYPOINT ["/usr/local/bin/gps-replayer"]
