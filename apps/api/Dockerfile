# syntax=docker/dockerfile:1
# Go API image. Build context: apps/api (see compose.yaml).
# Base images are pinned by digest; docs/runbooks/container-base-image-digests.md shows how to
# fill in and update the digests.

FROM golang:1.25-alpine@sha256:REPLACE_WITH_DIGEST AS build
WORKDIR /src
# Download modules in their own layer so code changes don't refetch them.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Static binary: the runtime image has no libc.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# Distroless static: CA certificates and tzdata, no shell or package manager.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:REPLACE_WITH_DIGEST
WORKDIR /app
COPY --from=build /out/api /app/api
COPY config.yaml /app/config.yaml
# 65532 is the distroless "nonroot" user.
USER 65532:65532
EXPOSE 8080
# No shell or curl here: the binary probes itself (`api healthcheck` calls GET /health).
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=5 CMD ["/app/api", "healthcheck"]
ENTRYPOINT ["/app/api"]
