# medi-snow

## Layout

- `apps/api`: Go API (`cd apps/api && go build ./... && go test ./...`; `make lint` runs gofmt, go vet and staticcheck). See `apps/api/CLAUDE.md`.
- `apps/web`: Next.js web portal (App Router, TypeScript strict). `pnpm --filter web dev` serves it at http://localhost:3000.

## Run both apps in containers

`docker compose up --build` builds `apps/api/Dockerfile` and `apps/web/Dockerfile` (definitions in `compose.yaml`) and starts:

- `api` at http://localhost:8080. `GET /health` returns 200; the compose healthcheck runs `/app/api healthcheck`, which calls it.
- `web` at http://localhost:3000, started once `api` reports healthy.

Both ports bind to 127.0.0.1 only. The base images are pinned by digest: [docs/runbooks/container-base-image-digests.md](docs/runbooks/container-base-image-digests.md) shows how to set and update them.

## Checks

The root `pnpm lint`, `pnpm typecheck`, `pnpm test` and `pnpm build` cover every package in the pnpm workspace (`pnpm-workspace.yaml`), so they check `apps/web` too.
