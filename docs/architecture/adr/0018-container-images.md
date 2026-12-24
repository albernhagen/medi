---
title: Container images for the API and web portal
status: accepted
date: 2026-12-13
---

# ADR-0018: Container images for the API and web portal

## Context

The API (`apps/api`) and the web portal (`apps/web`) ran only from source. The first step towards a deploy is that both run as containers, side by side, with one command (`docker compose up`). The images will later run in GCP, so they should already be small, run as a non-root user and come from base images that can't change under us.

## Decision

- Each app has its own multi-stage `Dockerfile`: a build stage with the full toolchain and a runtime stage with only what the app needs.
- API runtime: `gcr.io/distroless/static-debian12:nonroot`, holding one static Go binary (`CGO_ENABLED=0`) and `config.yaml`. No shell or package manager.
- Web runtime: `node:24-alpine` running Next.js `output: "standalone"`, which traces the server and only the packages it uses. Build context is the repo root, because the pnpm lockfile lives there.
- Every base image is pinned by digest. Updating one is a reviewed PR ([runbook](../../runbooks/container-base-image-digests.md)).
- Both images run as non-root users: uid 65532 (`nonroot`) for the API, `node` (uid 1000) for the web portal.
- The API exposes `GET /health`, returning 200 while it serves. Because the distroless image has no shell or curl, the binary has a `healthcheck` argument (`/app/api healthcheck`) that calls that route on 127.0.0.1 and exits 0 or 1.
- `compose.yaml` at the repo root starts `api` (port 8080) and `web` (port 3000); `web` waits for `api` to be healthy. Both have a healthcheck and a read-only root filesystem. Ports bind to 127.0.0.1.
- The `compose-smoke` CI job builds both images, starts the stack and requests both apps.

## Consequences

- Digests don't update themselves: someone has to bump them for base image security fixes. Dependabot's `docker` ecosystem could open those PRs; it needs a change to `.github/dependabot.yml`.
- With standalone output, `next start` prints a warning; the image runs `node apps/web/server.js` instead, and `pnpm --filter web dev` is unchanged.
- The healthcheck argument is part of the API binary's interface; it must keep working in every image.
