# The test tools' own image (MEDI-669, ADR-0259): cmd/mockproviders and cmd/mockseed, for
# compose.mock.yaml. It is never pushed or deployed; the production image is apps/api/Dockerfile.
# Build context: apps/api. Same pinned base images as there
# (docs/runbooks/container-base-image-digests.md).

FROM golang:1.25-alpine@sha256:1ae0735f00daffa3aaf1363a5184c0d2dc55c78e3db4ec70241cdac97bf84b59 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/mockproviders ./cmd/mockproviders \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/mockseed ./cmd/mockseed \
 && mkdir /out/ca

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
WORKDIR /app
COPY --from=build /out/mockproviders /app/mockproviders
COPY --from=build /out/mockseed /app/mockseed
# The recorded zone maps the stand-ins start from.
COPY internal/avalanche/testdata /app/recorded/avalanche/testdata
# A volume mounted here takes this folder's owner, so the tool can write its CA certificate.
COPY --from=build --chown=65532:65532 /out/ca /ca
USER 65532:65532
EXPOSE 8090
# -any-address: inside a container the port is reached from outside it. Compose publishes it on 127.0.0.1.
ENTRYPOINT ["/app/mockproviders"]
CMD ["-any-address", "-listen", "0.0.0.0:8090", "-recorded", "/app/recorded", "-ca-out", "/ca/ca.pem"]
