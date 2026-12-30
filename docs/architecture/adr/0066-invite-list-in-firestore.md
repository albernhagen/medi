---
title: The invite list lives in a Firestore collection, read over Firestore's REST API, with a command to change it
status: proposed; changing the list in prod superseded by ADR-0149; the REST calls and token code superseded by ADR-0168
date: 2026-12-26
---

# ADR-0066: The invite list lives in a Firestore collection, read over Firestore's REST API, with a command to change it

## Context

ADR-0059 kept the invite list in one environment setting holding one email, and said Firestore would take over (MEDI-94). Andy wants to invite about 10 friends without a redeploy. This is Medi's first Firestore store, so it sets the pattern for later ones.

The ticket asked for Google's Go client, `cloud.google.com/go/firestore`. The build sandbox could not download it: its dependency `google.golang.org/api` is served from `storage.googleapis.com`, which the sandbox refuses. The client also brings gRPC and OpenTelemetry, about 40 modules, for four calls.

## Decision

- **One document per invite.** The collection is `invites`. The document ID is the hex SHA-256 of the trimmed, lower-cased email (`auth.InviteID`), so the ID never shows the email. The document holds `email` (normalised, so the command can list it) and `addedAt`.
- **A port and an adapter.** `internal/auth` owns the `InviteList` port (`IsInvited`) and `ErrInvitesUnavailable`. `internal/auth/firestoreinvites` implements it, as `googlekeys` does for keys (ADR-0059).
- **Firestore's REST API over `net/http`, no client library.** `GET`, `PATCH` and `DELETE` on `projects/<id>/databases/(default)/documents/invites/<id>`, and a paged list capped at 3,000 documents. Each call has a 5-second timeout and a 1 MB answer cap. On Cloud Run the token is the service account's, from the metadata server, reused until a minute before it expires. Against the emulator the adapter uses plain HTTP and the emulator's admin token (`owner`).
- **Check on each request; remember a yes for 60 seconds and a no for 5.** `auth.Service` asks the list on every request unless it said yes for the same email less than 60 seconds ago, or no less than 5 seconds ago (at most 1,000 emails remembered). Requests for one email that arrive together share one lookup. The short no caps a stranger at one read per 5 seconds; the ticket first asked for a no never to be remembered. A removed email is refused within 60 seconds; a new invite works within 5 seconds.
- **Fail closed.** Any Firestore answer but found or not found, or no answer, is `ErrInvitesUnavailable`, and the API answers 503 `invites_unavailable`. A yes remembered in the last 60 seconds still counts during an outage; nobody new gets in.
- **The database is in the Firebase project** (`MEDI_AUTH_PROJECTID`). Locally the API reads the Firestore emulator from `FIRESTORE_EMULATOR_HOST`. It refuses to start with that setting unless it is local (`MEDI_APP_ENVIRONMENT=local`, no `K_SERVICE`) and the project starts with `demo-`. With the Auth emulator on, the Firestore emulator setting is required, so a local API never reads a real database.
- **Clients get nothing.** `firestore.rules` denies every read and write. Rules don't apply to the API's service account or the emulator's admin token, so only the API and the command touch the data.
- **A command changes the list.** `apps/api/cmd/invite` has `add <email>`, `remove <email>` and `list`. It refuses to run without `-project`, refuses a demo- project without the emulator and a real project with it, and prints the project it changed. Against Google it sends `GOOGLE_OAUTH_ACCESS_TOKEN` (from `gcloud auth print-access-token`) and the project as the quota project.
- The one-email setting is removed. This supersedes ADR-0059's invite-list bullet; the rest of ADR-0059 stands.

## Consequences

- Inviting or removing a friend is one command and no deploy.
- The local emulator starts with an empty list, so a developer invites a test account once per emulator start (`docs/runbooks/local-dev.md`).
- Every signed-in request costs one Firestore read, at most one per email per minute after a yes, and one per 5 seconds after a no. For 10 friends this stays far inside Firestore's free tier of 50,000 reads a day. A stranger could still use many Google accounts, so the rate limit still owed before deploy (R3, R-MEDI-95) also bounds reads.
- The deploy (M8) must give the API's service account read access to Firestore (`roles/datastore.viewer` is enough) and give Andy write access to run the command. Neither exists yet.
- If later stores need queries or transactions, the REST adapter may grow past what is worth hand-writing; switching to the Go client then is an adapter change behind the same port.
