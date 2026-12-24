---
title: Local Firebase emulators and Mailpit from pinned community images
status: accepted
date: 2026-12-24
---

# ADR-0034: Local Firebase emulators and Mailpit from pinned community images

## Context

Later milestones need sign-in (Firebase Auth), a database (Firestore) and email. Developers and CI should get all three locally, at no cost and without touching a real GCP project or sending real mail. `compose.yaml` already runs `api` and `web` ([ADR-0018](0018-container-images.md)).

Google publishes no official image for the Firebase emulators. The options were our own Dockerfile (Node, a JRE and `firebase-tools`) or a community image. Andy chose a community image pinned by digest (answer on MEDI-2, 2026-12-08).

## Decision

- `compose.yaml` gains a `firebase-emulators` service from `andreysenov/firebase-tools`, pinned by tag and digest (`16.0.1-node-24-slim@sha256:629c...`). It runs `firebase emulators:start --only=auth,firestore --project=demo-medi` with the repo's `firebase.json` mounted read-only.
- The project ID is `demo-medi`. The Firebase CLI treats any `demo-` project as fake: it needs no login, and the emulators never call a real project. `.firebaserc` sets the same default for anyone running the CLI by hand.
- Ports: emulator UI 4000, hub 4400, logs 4500, Auth 9099, Firestore 8081 (the API has 8080) and the Firestore websocket 9150. Inside the container the emulators listen on `0.0.0.0` so Docker can forward them; on the host every port binds to 127.0.0.1.
- `compose.yaml` gains a `mailpit` service from the project's own image `axllent/mailpit`, pinned by tag and digest: SMTP on 1025, web UI on 8025, at most 500 messages kept.
- Both services have healthchecks, so the `compose-smoke` CI job's `docker compose up --wait` fails if either does not start. The emulator check asks the hub (`GET /emulators`) that Auth, Firestore and the UI are running and loads the UI page.
- Both drop all Linux capabilities and set `no-new-privileges`. Mailpit's root filesystem is read-only with a 64 MB `/tmp`. The emulator container's is writable, because the CLI writes logs to `/tmp` and unpacks the emulator UI into its home (`/home/node/.cache/firebase`). It runs as the image's `node` user (uid 1000).

## Consequences

- A third party builds the emulator image. The digest pin stops a pushed tag from changing what runs, but every bump runs code we did not build: review the image's changes before bumping (R-MEDI-19 in [the security doc](../../security/local-emulators.md)).
- Digests don't update themselves; the [runbook](../../runbooks/container-base-image-digests.md) covers both new images.
- The image ships the Firestore emulator but not the emulator UI. The CLI downloads the UI from `storage.googleapis.com` each time a new container starts, and exits if it can't, so `docker compose up` needs network after a `docker compose down`.
- `firebase.json` binds the emulators to `0.0.0.0`. Running `firebase emulators:start` on the host with it exposes them on every interface; use compose instead.
- Code that talks to the emulators later sets `FIREBASE_AUTH_EMULATOR_HOST` and `FIRESTORE_EMULATOR_HOST` and uses the `demo-medi` project ID.
