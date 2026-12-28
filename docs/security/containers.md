# Security: container images and local compose

Covers `apps/api/Dockerfile`, `apps/web/Dockerfile`, `compose.yaml` and the API's `GET /health` route ([ADR-0018](../architecture/adr/0018-container-images.md)).

## Entry points

| Entry point             | Who can reach it                  | Authn/authz | Note                                                      |
| ----------------------- | --------------------------------- | ----------- | --------------------------------------------------------- |
| `GET /health` (API)     | Anyone who can reach the API port | None        | Returns `{"status":"ok"}` only; no data, no provider call |
| `api healthcheck` arg   | Whoever can exec in the container | n/a         | Calls `http://127.0.0.1:<port>/health`; no other target   |
| Compose ports 8080/3000 | Processes on the host machine     | None        | Bound to 127.0.0.1, not to the network                    |

## Mitigations in place

- Both images run as non-root users (API uid 65532, web uid 1000). The API runtime is distroless: no shell or package manager.
- Base images are pinned by digest, so a moved tag can't change what gets built.
- Compose drops all Linux capabilities and sets `no-new-privileges` for both services. Both root filesystems are read-only; the web container's only writable path is a 64 MB tmpfs for Next.js's cache.
- The web runtime files are owned by root, so the app user can't rewrite them.
- The `compose-smoke` CI job builds both images and runs the stack on every PR, so a bad digest or a broken healthcheck fails the PR.
- `.dockerignore` files keep `.env*`, host `node_modules`, build output and test data out of the build context.

## Open risks

| ID          | Risk                                                                           | Severity | Status    | Owner | Mitigation / next step                                                                                                                                      |
| ----------- | ------------------------------------------------------------------------------ | -------- | --------- | ----- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-16   | Pinned base images miss security fixes because nothing bumps the digests       | medium   | open      | Andy  | Add Dependabot's `docker` ecosystem for `apps/api` and `apps/web`; until then, the runbook                                                                  |
| R-MEDI-16-2 | The API has no auth; publishing port 8080 beyond 127.0.0.1 exposes every route | medium   | mitigated | Andy  | 2026-12-28: every route but the health checks needs sign-in (MEDI-95). Keep the 127.0.0.1 binding: a local API accepts unsigned emulator tokens (R-MEDI-93) |
