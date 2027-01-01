# Security: container images and local compose

Covers `apps/api/Dockerfile`, `apps/web/Dockerfile`, `compose.yaml` and the API's `GET /health` route ([ADR-0018](../architecture/adr/0018-container-images.md)).

## Entry points

| Entry point                          | Who can reach it                                                                                            | Authn/authz                  | Note                                                                                        |
| ------------------------------------ | ----------------------------------------------------------------------------------------------------------- | ---------------------------- | ------------------------------------------------------------------------------------------- |
| `GET /health` (API)                  | Anyone who can reach the API port                                                                           | None                         | Returns `{"status":"ok"}` only; no data, no provider call                                   |
| `api healthcheck` arg                | Whoever can exec in the container                                                                           | n/a                          | Calls `http://127.0.0.1:<port>/health`; no other target                                     |
| Compose stack ports (`compose.yaml`) | Processes on the dev machine: web 3000, API 8080, emulators 4000-4500, 8081, 9099, 9150, Mailpit 1025, 8025 | None; all bound to 127.0.0.1 | Listed in `docs/runbooks/local-dev.md`; never publish on a shared network (R3, R-MEDI-19-2) |

## Mitigations in place

- Both images run as non-root users (API uid 65532, web uid 1000). The API runtime is distroless: no shell or package manager.
- Base images are pinned by digest, so a moved tag can't change what gets built.
- The certificate authorities the API trusts come from the build image (`golang:1.26-alpine`), copied over distroless's older Debian list, which lacked a root that British Columbia's snow readings need (MEDI-917). The image's digest pins the list. The build fails if the list lacks that root (`apps/api/cmd/rootcheck`). Certificate checks stay on, with no exception for any host ([ADR-0382](../architecture/adr/0382-api-trusts-the-build-images-certificate-list.md)).
- Compose drops all Linux capabilities and sets `no-new-privileges` for both services. Both root filesystems are read-only; the web container's only writable path is a 64 MB tmpfs for Next.js's cache.
- The web runtime files are owned by root, so the app user can't rewrite them.
- The `compose-smoke` CI job builds both images and runs the stack on every PR, so a bad digest or a broken healthcheck fails the PR.
- `.dockerignore` files keep `.env*`, host `node_modules`, build output and test data out of the build context.

## Open risks

| ID          | Risk                                                                           | Severity | Status    | Owner | Mitigation / next step                                                                   |
| ----------- | ------------------------------------------------------------------------------ | -------- | --------- | ----- | ---------------------------------------------------------------------------------------- |
| R-MEDI-16   | Pinned base images miss security fixes because nothing bumps the digests       | medium   | mitigated | Andy  | Dependabot proposes new digests weekly for the three Dockerfiles; `compose.yaml` by hand |
| R-MEDI-16-2 | The API has no auth; publishing port 8080 beyond 127.0.0.1 exposes every route | medium   | open      | Andy  | Keep the 127.0.0.1 binding; put the API behind the portal's session check before deploy  |
