# Security: local Firebase emulators and Mailpit

Covers the `firebase-emulators` and `mailpit` services in `compose.yaml`, `firebase.json` and `.firebaserc` ([ADR-0034](../architecture/adr/0034-local-firebase-emulators-and-mailpit.md)). Both are local development tools; neither is deployed.

## Entry points

In short:

- **Entry point:** Local emulators and Mailpit (ADR-0034)
- **Who can reach it:** Processes on the dev machine or CI runner (127.0.0.1 ports)
- **Authn/authz:** None; `demo-medi` project needs no credentials
- **Note:** Community emulator image pinned by digest (R-MEDI-19)

In detail:

| Entry point                           | Who can reach it              | Authn/authz | Note                                                               |
| ------------------------------------- | ----------------------------- | ----------- | ------------------------------------------------------------------ |
| Emulator UI, hub and logs (4000-4500) | Processes on the host machine | None        | Bound to 127.0.0.1; reads and changes all emulator data            |
| Auth emulator (9099)                  | Processes on the host machine | None        | Fake users and tokens; tokens are unsigned and never valid in prod |
| Firestore emulator (8081, 9150)       | Processes on the host machine | None        | `firestore.rules` denies clients; the admin token `owner` skips it |
| Mailpit SMTP (1025) and UI (8025)     | Processes on the host machine | None        | Catches mail; never relays it                                      |

## Mitigations in place

- The emulators run with the `demo-medi` project ID. The Firebase CLI needs no login for a `demo-` project and the emulators never reach a real GCP project, so no credential is mounted or needed.
- The emulator UI is not in the image: the Firebase CLI downloads it from `storage.googleapis.com` when a new container starts. The CLI version is fixed by the image digest, and it checks the download's size, MD5 and SHA-256 before using it, so a changed file is refused.
- Every port binds to 127.0.0.1 on the host.
- Both images are pinned by tag and digest, so a re-pushed tag can't change what runs.
- Both containers drop all Linux capabilities and set `no-new-privileges`. Mailpit's root filesystem is read-only. `firebase.json`, `.firebaserc` and `firestore.rules` are mounted read-only.
- Mailpit keeps at most 500 messages, in a 64 MB tmpfs that is gone when the container stops.

## Open risks

| ID          | Risk                                                                                                                              | Severity | Status | Owner | Mitigation / next step                                                                                        |
| ----------- | --------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------------------- |
| R-MEDI-19   | The emulator image (`andreysenov/firebase-tools`) is built by one community maintainer; a bad release runs on dev machines and CI | medium   | open   | Andy  | Pinned by digest; review the image's source changes before each bump; mount no credentials or secrets into it |
| R-MEDI-19-2 | `firebase.json` binds the emulators to `0.0.0.0`; running `firebase emulators:start` on the host exposes them to the network      | low      | open   | Andy  | Run the emulators through compose, which binds the host ports to 127.0.0.1                                    |
