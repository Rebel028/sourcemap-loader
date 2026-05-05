# syntax=docker/dockerfile:1.7

# ---- Build stage ----
FROM golang:1.25-alpine AS build

WORKDIR /src

# Cache dependency download layer.
COPY go.mod go.sum* ./
RUN go mod download

# Copy source.
COPY . .

# Build a fully-static binary suitable for distroless/static.
ENV CGO_ENABLED=0 GOOS=linux
ARG TARGETARCH
RUN GOARCH=${TARGETARCH:-amd64} go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/sourcemap-loader \
    ./cmd/server

# Pre-create /data with nonroot ownership (uid/gid 65532 = distroless nonroot)
# so the runtime container can write to it without an external volume.
RUN mkdir -p /out/data && chown -R 65532:65532 /out/data

# ---- Runtime stage ----
FROM gcr.io/distroless/static:nonroot

WORKDIR /app

COPY --from=build /out/sourcemap-loader /app/sourcemap-loader
COPY --from=build --chown=65532:65532 /out/data /data

# Default downloads location inside the container; mount a volume here for
# persistence across container restarts.
ENV DOWNLOADS_ROOT=/data
VOLUME ["/data"]

EXPOSE 8080

USER nonroot:nonroot

ENTRYPOINT ["/app/sourcemap-loader"]
