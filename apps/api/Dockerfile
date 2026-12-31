# Go API image. Build context: apps/api (see compose.yaml).
# Base images are pinned by digest; docs/runbooks/container-base-image-digests.md shows how to update
# them.

FROM golang:1.25-alpine@sha256:1ae0735f00daffa3aaf1363a5184c0d2dc55c78e3db4ec70241cdac97bf84b59 AS build
WORKDIR /src
# Download modules in their own layer so code changes don't refetch them.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Static binary: the runtime image has no libc.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api
# The digest command and its scheduler run from this image too: compose's digest-cron service, and the
# prod Cloud Run job, which overrides the entrypoint with `/app/digest -project <id>` (MEDI-204). The
# API's entrypoint stays /app/api.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/digest ./cmd/digest \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/digestcron ./cmd/digestcron \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/videoforecast ./cmd/videoforecast \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/forecastcheck ./cmd/forecastcheck \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/benchmark ./cmd/benchmark

# Distroless static: CA certificates and tzdata, no shell or package manager.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
WORKDIR /app
COPY --from=build /out/api /app/api
COPY --from=build /out/digest /app/digest
COPY --from=build /out/digestcron /app/digestcron
# The video transcript command (MEDI-420): a later Cloud Run job runs `/app/videoforecast -project <id>`.
COPY --from=build /out/videoforecast /app/videoforecast
# The forecast record command (MEDI-343): the medi-forecast-check job runs `/app/forecastcheck -project <id>`.
COPY --from=build /out/forecastcheck /app/forecastcheck
# The benchmark site command (MEDI-367): the medi-benchmark job runs `/app/benchmark -project <id>`.
COPY --from=build /out/benchmark /app/benchmark
COPY config.yaml /app/config.yaml
# 65532 is the distroless "nonroot" user.
USER 65532:65532
EXPOSE 8080
# No shell or curl here: the binary probes itself (`api healthcheck` calls GET /health).
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=5 CMD ["/app/api", "healthcheck"]
ENTRYPOINT ["/app/api"]
