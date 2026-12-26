# Invite list

Medi lets in only the emails on its invite list. The list lives in the Firestore collection `invites`, and a command adds or removes one email without a redeploy (MEDI-94, [ADR-0066](../architecture/adr/0066-invite-list-in-firestore.md)). It replaces MEDI-93's one-email environment setting, which is gone.

## Product

- **Invite a friend:** run the command with `add <email>`. They can sign in at once, or within 5 seconds if they just tried.
- **Remove a friend:** run it with `remove <email>`. Within 60 seconds every API request with their token gets 403 `not_invited`, and the sign-in page says the email isn't invited.
- **See the list:** `list` prints each invited email and the count.
- **Database down:** every signed-in route answers 503 `invites_unavailable`, and the sign-in page says "Sign-in didn't work. Try again in a few minutes." Nobody new gets in. Someone the API checked in the last 60 seconds keeps working until that minute is up.
- Emails are compared trimmed and in lower case, so `Friend@Example.com` and `friend@example.com` are one invite.

Run the command from `apps/api`. It always needs `-project`, and prints the project it changed:

```sh
# Local emulator (compose must be up)
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/invite -project demo-medi add friend@example.com
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/invite -project demo-medi list
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/invite -project demo-medi remove friend@example.com

# A real project (after M8), with your own gcloud login
GOOGLE_OAUTH_ACCESS_TOKEN="$(gcloud auth print-access-token)" go run ./cmd/invite -project <project-id> add friend@example.com
```

It stops with an error, and changes nothing, when `-project` is missing, when the email isn't an address, when `FIRESTORE_EMULATOR_HOST` is set for a project that doesn't start with `demo-`, or when a `demo-` project is used without the emulator.

## Architecture

- **Port** (`apps/api/internal/auth`): `InviteList.IsInvited`, `InviteID` (hex SHA-256 of the normalised email, the document ID) and `ErrInvitesUnavailable`. `Service.Me` asks the list after the token checks out, remembers a yes for `InviteCacheTTL` (60 seconds) and a no for `NotInvitedCacheTTL` (5 seconds), at most 1,000 emails. Requests for one email that arrive together share one lookup.
- **Adapter** (`apps/api/internal/auth/firestoreinvites`): Firestore's REST API over `net/http`. `IsInvited`, `Add` (writes `email` and `addedAt`), `Remove` and `List` (300 per page, at most 10 pages). 5-second timeout, 1 MB answer cap. `MetadataTokens` gets Cloud Run's service account token; the emulator gets the admin token `owner`. Errors never hold the URL, which holds the email's hash.
- **API wiring** (`apps/api/cmd/api/app.go`, `middleware.go`): the emulator when `FIRESTORE_EMULATOR_HOST` is set, otherwise Firestore with the metadata token. `ErrInvitesUnavailable` becomes 503 `invites_unavailable`.
- **Config** (`apps/api/internal/config`): reads `FIRESTORE_EMULATOR_HOST`. The API refuses to start with it unless it is local and the project starts with `demo-`, and refuses the Auth emulator without it.
- **Command** (`apps/api/cmd/invite`): checks every argument before it opens the store.
- **Rules** (`firestore.rules`, loaded by `firebase.json`): deny every client read and write.
- Tests: `apps/api/internal/auth/auth_test.go`, `apps/api/internal/auth/firestoreinvites/firestoreinvites_test.go` (a fake Firestore, plus a check of `firestore.rules`), `apps/api/cmd/invite/main_test.go`, `apps/api/cmd/api/me_test.go`, `apps/api/internal/config/config_test.go`. With the emulator up: `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/auth/firestoreinvites/` checks add, list and remove, and that the rules refuse a client without admin rights.
