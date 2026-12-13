# Set or update the container base image digests

The Dockerfiles pin each base image by tag and digest (`image:tag@sha256:...`), so a rebuild uses the exact image that was reviewed. Docker uses the digest and ignores the tag; the tag is there for people.

| Dockerfile            | Image                                       | Stages         |
| --------------------- | ------------------------------------------- | -------------- |
| `apps/api/Dockerfile` | `golang:1.25-alpine`                        | build          |
| `apps/api/Dockerfile` | `gcr.io/distroless/static-debian12:nonroot` | runtime        |
| `apps/web/Dockerfile` | `node:24-alpine`                            | build, runtime |

## When

- `docker compose up --build` fails with `invalid reference format` on a `FROM` line: a digest is still the placeholder `REPLACE_WITH_DIGEST`.
- A base image has a security fix you want, or the Go or Node version moves (`apps/api/go.mod`, `.nvmrc`).

## Steps

1. Look up each multi-platform index digest:

   ```sh
   docker buildx imagetools inspect golang:1.25-alpine --format '{{json .Manifest.Digest}}'
   docker buildx imagetools inspect gcr.io/distroless/static-debian12:nonroot --format '{{json .Manifest.Digest}}'
   docker buildx imagetools inspect node:24-alpine --format '{{json .Manifest.Digest}}'
   ```

2. Replace the `sha256:...` part of each matching `FROM` line with the digest. The web Dockerfile uses `node:24-alpine` twice; both lines get the same digest.
3. Check: `docker compose up --build`, then `docker compose ps` shows `api` as `healthy`, `curl -i http://localhost:8080/health` returns 200 and http://localhost:3000 serves the page.
4. Open a PR with the Dockerfile changes.
