# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS builder

RUN GOBIN=/out go install github.com/tsenart/vegeta/v12@v12.13.0

WORKDIR /src
COPY go.mod ./
COPY . ./
RUN --mount=type=cache,target=/root/.cache/go-build,sharing=locked \
    CGO_ENABLED=0 go build \
    -buildvcs=false \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/gps-vegeta-targets \
    ./cmd/gps-vegeta-targets
RUN --mount=type=cache,target=/root/.cache/go-build,sharing=locked \
    CGO_ENABLED=0 go build \
    -buildvcs=false \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/gps-simulator-targets \
    ./cmd/gps-simulator-targets
RUN --mount=type=cache,target=/root/.cache/go-build,sharing=locked \
    CGO_ENABLED=0 go build \
    -buildvcs=false \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/simulator-service \
    ./cmd/simulator-service

FROM alpine:3.23

RUN addgroup -S simulator && adduser -S simulator -G simulator
COPY --from=builder /out/vegeta /usr/local/bin/vegeta
COPY --from=builder /out/gps-vegeta-targets /usr/local/bin/gps-vegeta-targets
COPY --from=builder /out/gps-simulator-targets /usr/local/bin/gps-simulator-targets
COPY --from=builder /out/simulator-service /usr/local/bin/simulator-service
COPY --chmod=755 run-gps-benchmark.sh /usr/local/bin/run-gps-benchmark
RUN sed -i 's/\r$//' /usr/local/bin/run-gps-benchmark

USER simulator
WORKDIR /simulator
EXPOSE 8090

ENTRYPOINT ["simulator-service"]
