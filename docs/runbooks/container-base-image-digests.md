# Update the container base image digests

The Dockerfiles pin each base image by tag and digest (`image:tag@sha256:...`), so a rebuild uses the exact image that was reviewed. Docker uses the digest and ignores the tag; the tag is there for people.

| Dockerfile                                           | Image                                       | Stages         |
| ---------------------------------------------------- | ------------------------------------------- | -------------- |
| `apps/api/Dockerfile`                                | `golang:1.25-alpine`                        | build          |
| `apps/api/Dockerfile`                                | `gcr.io/distroless/static-debian12:nonroot` | runtime        |
| `apps/web/Dockerfile`                                | `node:24-alpine`                            | build, runtime |
| `apps/api/cmd/mockproviders/Dockerfile` (test tools) | the two of `apps/api/Dockerfile`            | build, runtime |

`compose.yaml` pins two third-party images the same way, in its `image:` lines:

| Service              | Image                                            |
| -------------------- | ------------------------------------------------ |
| `firebase-emulators` | `andreysenov/firebase-tools:16.0.1-node-24-slim` |
| `mailpit`            | `axllent/mailpit:v1.35.1`                        |

The emulator image comes from one community maintainer (R-MEDI-19 in `docs/security/local-emulators.md`). Before moving it to a new tag, read what changed in its source repository since the pinned one.

## When

- A base image has a security fix you want, or the Go or Node version moves (`apps/api/go.mod`, `.nvmrc`).

## Steps

1. Look up each multi-platform index digest:

   ```sh
   docker buildx imagetools inspect golang:1.25-alpine --format '{{json .Manifest.Digest}}'
   docker buildx imagetools inspect gcr.io/distroless/static-debian12:nonroot --format '{{json .Manifest.Digest}}'
   docker buildx imagetools inspect node:24-alpine --format '{{json .Manifest.Digest}}'
   docker buildx imagetools inspect andreysenov/firebase-tools:16.0.1-node-24-slim --format '{{json .Manifest.Digest}}'
   docker buildx imagetools inspect axllent/mailpit:v1.35.1 --format '{{json .Manifest.Digest}}'
   ```

2. Replace the `sha256:...` part of each matching `FROM` line (or `image:` line in `compose.yaml`) with the digest. The web Dockerfile uses `node:24-alpine` twice; both lines get the same digest. `apps/api/cmd/mockproviders/Dockerfile` gets the same two digests as `apps/api/Dockerfile`.
3. Check: `docker compose up --build`, then `docker compose ps` shows every service as `healthy`, http://localhost:4000 shows the emulator UI, http://localhost:8025 shows Mailpit, `curl -i http://localhost:8080/health` returns 200 and http://localhost:3000 serves the page.
4. Open a PR with the changes. The `compose-smoke` CI job builds both images and runs the stack again.
