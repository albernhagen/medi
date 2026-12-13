# medi-snow

## Layout

- `apps/api`: Go API (`cd apps/api && go build ./... && go test ./... && make lint`; `make lint` runs gofmt, go vet and staticcheck). See `apps/api/CLAUDE.md`.
- `apps/web`: Next.js web portal (App Router, TypeScript strict). `pnpm --filter web dev` serves it at http://localhost:3000.

The root `pnpm lint`, `pnpm typecheck`, `pnpm test` and `pnpm build` cover every package in the pnpm workspace (`pnpm-workspace.yaml`), so they check `apps/web` too.
