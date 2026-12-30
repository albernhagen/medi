---
title: The invite list uses Google's Go Firestore client
status: proposed
date: 2026-12-30
---

# ADR-0168: The invite list uses Google's Go Firestore client

## Context

ADR-0066 wrote the invite list's Firestore calls and its access-token code by hand, because the build sandbox couldn't download `cloud.google.com/go/firestore`. It still can't: a build agent is refused `storage.googleapis.com`, where large Go modules are served. This change was made in a session that can reach it (MEDI-147). The invite list decides who may sign in, so its credentials and retries are better left to Google's code.

## Decision

- **`internal/auth/firestoreinvites` uses `cloud.google.com/go/firestore`.** Its own REST calls, `TokenSource` and metadata-server code are deleted. This supersedes ADR-0066's bullet "Firestore's REST API over `net/http`, no client library"; the rest of ADR-0066 stands, and the documents are the same.
- **Credentials.** The API and the digest use Application Default Credentials, on Cloud Run the runtime service account's. The `invite` command passes `GOOGLE_OAUTH_ACCESS_TOKEN` and the project as the quota project. With an emulator host the adapter makes its own connection with the emulator's admin token, and no Google credential is looked up.
- **5 seconds for each operation,** the client's own retries included. A whole list has the same 5 seconds, and more than 3,000 documents is an error.
- **Errors give the status code only.** Firestore's messages name the document, whose ID is the email's hash.
- **A missing database is an error, not "not invited".** Firestore answers NotFound for both. The client gives a snapshot only when the document is what's missing, so the adapter can tell. The REST code couldn't.
- **One client for the life of the process, never closed.** Each process makes one, nothing is buffered in it, and exit closes the connection.
- **Version 1.25.0,** the newest that builds with the Go 1.25 the image and CI use. Later ones need Go 1.26.
- **Only the invite list moves.** Every other store keeps `internal/firestorerest`.

## Consequences

- About 27 more Go modules, gRPC and OpenTelemetry among them, for Dependabot to keep current. The API binary grows from 36 to 43 MB and the digest's from 21 to 29 MB.
- Medi has two ways to call Firestore until the other stores move or this one moves back. A new store uses `internal/firestorerest`.
- Removing an invite is one call, and a second only when there was none.
- With Firestore down, a signed-in request without a remembered yes can wait the full 5 seconds before its 503, because the client tries again.
- The API and the digest refuse to start when they find no Google credential, instead of failing at the first request.
- Rejected: moving the invite list to `internal/firestorerest` (fewer modules, but the sign-in path keeps hand-written token code); moving every store now (transactions and queries in a dozen adapters, for no change a user sees).
