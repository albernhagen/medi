# The made-up data tools (MEDI-669): the stand-ins for the outside services, and the seed command. A test image
# for compose.mock.yaml, never deployed; the production image is apps/api/Dockerfile. Build context: apps/api.
# The base images are the production image's; docs/runbooks/container-base-image-digests.md shows how to update
# them.

FROM golang:1.26-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The runtime stage takes this image's trusted certificate list, which is newer than distroless's
# (MEDI-917). The build stops if the list lacks a root an outside source needs.
RUN go run ./cmd/rootcheck /etc/ssl/certs/ca-certificates.crt
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/mockproviders ./cmd/mockseed \
 && mkdir /out/ca

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
WORKDIR /app
# Trusted certificate authorities from the build stage, over distroless's older list (MEDI-917,
# docs/runbooks/container-base-image-digests.md).
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/mockproviders /app/mockproviders
COPY --from=build /out/mockseed /app/mockseed
# The recorded answers whose outlines and names the stand-ins use.
COPY internal/avalanche/testdata /app/internal/avalanche/testdata
# The folder the CA certificate goes to. A new volume mounted here takes its owner, so the tool can write to it.
COPY --from=build --chown=65532:65532 /out/ca /ca
USER 65532:65532
EXPOSE 8899
HEALTHCHECK --interval=5s --timeout=3s --start-period=10s --retries=5 CMD ["/app/mockproviders", "healthcheck"]
ENTRYPOINT ["/app/mockproviders"]
