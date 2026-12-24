# medi-snow

## Layout

- `apps/api`: Go API (`cd apps/api && go build ./... && go test ./...`; `make lint` runs gofmt, go vet and staticcheck). See `apps/api/CLAUDE.md`.
- `apps/web`: Next.js web portal (App Router, TypeScript strict). `pnpm --filter web dev` serves it at http://localhost:3000. Its server reads `MEDI_API_URL`, the Go API's base URL (for example `MEDI_API_URL=http://localhost:8080 pnpm --filter web dev`); without it, lookups show an error.

## Run the local stack in containers

`docker compose up --build` builds `apps/api/Dockerfile` and `apps/web/Dockerfile` (definitions in `compose.yaml`) and starts:

- `api` at http://localhost:8080. `GET /health` returns 200; the compose healthcheck runs `/app/api healthcheck`, which calls it. The API needs `MEDI_APP_USERAGENT` (a contact URL, sent to every provider) and exits at startup without it; compose sets it ([docs/features/provider-user-agent.md](docs/features/provider-user-agent.md)). To run `./bin/api` by hand, export it first.
- `web` at http://localhost:3000, started once `api` reports healthy. Compose sets `MEDI_API_URL=http://api:8080`, so the web server reaches the API over the compose network.

- `firebase-emulators`: Firebase Auth and Firestore emulators with the `demo-medi` project ID, which needs no credentials. Emulator UI at http://localhost:4000, Auth on 9099, Firestore on 8081. Ports and project come from `firebase.json` and `.firebaserc`.
- `mailpit`: catches outgoing email. SMTP on 1025, inbox UI at http://localhost:8025.

The last two are local tools only ([docs/features/local-emulators.md](docs/features/local-emulators.md)). Every port binds to 127.0.0.1 only. The base images and the emulator and Mailpit images are pinned by digest: [docs/runbooks/container-base-image-digests.md](docs/runbooks/container-base-image-digests.md) shows how to update them.

## Checks

The root `pnpm lint`, `pnpm typecheck`, `pnpm test` and `pnpm build` cover every package in the pnpm workspace (`pnpm-workspace.yaml`), so they check `apps/web` too.
