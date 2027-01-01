# Local Firebase emulators and Mailpit

`docker compose up` starts fake Firebase Auth, Firestore and an email catcher next to the API and web portal, so sign-in, data and email work locally with no cloud account and no cost ([ADR-0034](../architecture/adr/0034-local-firebase-emulators-and-mailpit.md)).

## Use it

| What                   | Address                           |
| ---------------------- | --------------------------------- |
| Emulator UI            | http://localhost:4000             |
| Auth emulator          | `localhost:9099`                  |
| Firestore emulator     | `localhost:8081`                  |
| Mailpit web UI (inbox) | http://localhost:8025             |
| Mailpit SMTP           | `localhost:1025`, no auth, no TLS |
| Firebase project ID    | `demo-medi`                       |

- Point Firebase SDKs at the emulators with `FIREBASE_AUTH_EMULATOR_HOST=localhost:9099` and `FIRESTORE_EMULATOR_HOST=localhost:8081`, and the project ID `demo-medi`. From another compose service, use `firebase-emulators` as the host name; for SMTP, `mailpit:1025`.
- Emulator data lives in the container only. `docker compose down` or a restart clears it.
- A new emulator container downloads the emulator UI before it starts, so the first start after `docker compose down` needs network. Offline, the container exits with `Failed to make request to https://storage.googleapis.com/...`.
- Mailpit keeps the newest 500 messages.

## How it works

- `firebase.json` (repo root) sets the emulator ports and loads `firestore.rules`, which deny every client read and write ([invites.md](invites.md)). `.firebaserc` sets the default project to `demo-medi`. Compose mounts all three read-only into the `firebase-emulators` container and runs `firebase emulators:start --only=auth,firestore --project=demo-medi`.
- The emulator healthcheck passes once the emulator hub (port 4400) reports Auth, Firestore and the UI running and the UI page loads. Mailpit's healthcheck runs `/mailpit readyz`.
- The `compose-smoke` CI job runs `docker compose up --wait`, which fails if any service is not healthy within the timeout. It then requests the emulator UI and Mailpit from the host.
- The `firestore-emulator` CI job starts only `firebase-emulators`, with `compose.mock.yaml` so that it doesn't download the emulator UI, and runs `make test-emulator` in `apps/api`: every Go test named `TestEmulator_...`, which are the Firestore adapters' tests. It runs on every pull request and stops after 10 minutes. An HTTP call from these tests to an outside service fails, because the command points their proxy setting at a closed port.
