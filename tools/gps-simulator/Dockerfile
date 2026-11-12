# syntax=docker/dockerfile:1
# Build gps-simulator: server mô phỏng tài xế. Build context là thư mục gốc repo.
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
    -o /out/gps-simulator \
    ./cmd/gps-simulator

FROM alpine:3.23
RUN addgroup -S simulator && adduser -S simulator -G simulator
COPY --from=builder /out/gps-simulator /usr/local/bin/gps-simulator
USER simulator
ENTRYPOINT ["/usr/local/bin/gps-simulator"]
EXPOSE 8090
