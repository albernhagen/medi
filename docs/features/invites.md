# Invite list

Medi lets in only the emails on its invite list. The list lives in the Firestore collection `invites`, and the owner changes it on the site (MEDI-362, [ADR-0149](../architecture/adr/0149-the-owner-manages-invites-on-the-site.md)). A command does the same for local development (MEDI-94, [ADR-0066](../architecture/adr/0066-invite-list-in-firestore.md)).

## Product

The owner is the one account `MEDI_OWNEREMAIL` names. The last item of their main navigation is "Admin" ([app-shell.md](app-shell.md)), which opens `/admin`, the page for what only the owner may do. Invites is its first section; [Status](admin-status.md) is under it. For anyone else there is no item, and the page is a 404. The old address, `/invites`, sends the owner to `/admin` and is a 404 for anyone else. A signed-out visitor to either goes to sign-in, and lands on Areas after it.

When Medi can't check who is asking (the API is down or times out), both addresses say only "This page didn't load. Reload it in a few minutes." This can also happen on the reload after a change; reload later to see the list as saved.

- **Invite a friend:** type the email of their Google account and press Invite. They can sign in at once, or within 5 seconds if they just tried, and get a welcome email with their address, a link to Medi and how to start.
- **The email didn't go:** the person is still invited, and the page says why no email was sent. "Send welcome again" sends another. Two presses within a minute send one email, and at most 20 go out in a UTC day; every press counts.
- **Remove a friend:** press Remove, then confirm. Within 60 seconds every API request with their token gets 403 `not_invited`, and the sign-in page says the email isn't invited. Their saved areas are kept. The owner can't remove themselves.
- **The list didn't load:** the Invites section says so. The Admin heading and any other section stay.
- **See the list:** every invited email in alphabetical order, with the count and when each person last used Medi. The page stops at 100 people, because the daily email refuses to run past that.
- **When each person last used Medi** (MEDI-608, [ADR-0229](../architecture/adr/0229-keep-the-day-each-person-last-used-medi.md)): shows whether an invite worked and who no longer uses Medi. Using Medi means any signed-in request, such as opening a page, not the moment of signing in.
  - "Last used Medi Dec 31, 2026": the day, in UTC.
  - "Hasn't used Medi yet": invited since Medi keeps the day, and not seen.
  - "No record yet of when they last used Medi": invited before that, and not back since. They may have used it earlier.
  - Medi keeps only that one day per person: no time, page, place or history. Removing the person deletes it. Inviting them again starts at "Hasn't used Medi yet".
- **Choose who sees CAIC's full Regional Discussion and Colorado's reported avalanches** (MEDI-607, [ADR-0239](../architecture/adr/0239-the-owner-picks-caic-readers-on-the-admin-page.md)): each person, the owner too, has a switch named for both. On, they read the full text on a Colorado forecast and get the [avalanches reported to CAIC](avalanche-activity.md) on that page, on the [Areas map](areas-map.md) and from Claude. Off, they get a link to CAIC's site and none of those reports. Turning it on asks first, names both and says that CAIC's terms prohibit automated reading. It works within a minute. At most 3 people can be turned on, and the page says so when that is reached. Someone the server's settings name shows as on, with no switch. More in [CAIC Regional Discussion](caic-regional-discussion.md).
- **The change failed:** the page says it didn't go through. When no answer came back, it says it couldn't confirm the change; the list shows what is saved.
- **Database down:** every signed-in route answers 503 `invites_unavailable`, and the sign-in page says "Sign-in didn't work. Try again in a few minutes." Nobody new gets in. Someone the API checked in the last 60 seconds keeps working until that minute is up.
- Emails are compared trimmed and in lower case, so `Friend@Example.com` and `friend@example.com` are one invite.

## The command

The command sends no welcome email. Run it from `apps/api`. It always needs `-project`, and prints the project it changed:

```sh
# Local emulator (compose must be up)
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/invite -project demo-medi add friend@example.com
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/invite -project demo-medi list
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/invite -project demo-medi remove friend@example.com

# A real project, with your own gcloud login (only if the page is not available)
GOOGLE_OAUTH_ACCESS_TOKEN="$(gcloud auth print-access-token)" go run ./cmd/invite -project <project-id> add friend@example.com
```

It stops with an error, and changes nothing, when `-project` is missing, when the email isn't an address, when `FIRESTORE_EMULATOR_HOST` is set for a project that doesn't start with `demo-`, or when a `demo-` project is used without the emulator.

## API

All five answer only the owner; anyone else gets 403 `not_owner`. A body is `{"email":"friend@example.com"}`.

| Route                           | Answer                                                                                                                                                                                                             |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `GET /invites`                  | `{"people":[...],"emails":[...],"owner":"..."}`; see below                                                                                                                                                         |
| `POST /invites`                 | 200 `{"email":"...","welcome":"sent"}`; `welcome` can also be `failed`, `daily_limit` or `off`. For someone already invited it only sends the email. 409 `invite_limit` at 100                                     |
| `POST /invites/welcome`         | As `POST /invites`, but only for someone on the list: 404 `invite_not_found` otherwise                                                                                                                             |
| `POST /invites/remove`          | 204, also when the email wasn't on the list. 400 `own_invite` for the owner's own                                                                                                                                  |
| `POST /invites/caic-discussion` | Its body is `{"email":"friend@example.com","on":true}`. 204. 404 `invite_not_found` for someone not on the list, 409 `caic_limit` for a fourth reader, 409 `caic_setting` for someone `MEDI_CAIC_OWNEREMAIL` names |

Each person in `people` is `{"email":"...","lastUsedOn":"2026-12-31","notUsedYet":false,"caicDiscussion":"off"}`. `lastUsedOn` is left out when no day is stored; `notUsedYet` is then true, or false when there is no record. `caicDiscussion` is `off`, `on` (the owner chose them), `setting` (`MEDI_CAIC_OWNEREMAIL` names them) or `over_limit` (chosen, but 3 others read it, so they get the link). `emails` holds the same emails for a web page from before `people` existed, which is live while a deploy rolls out.

A bad email is 400 `invalid_email`. 503 `invites_unavailable` means Firestore couldn't be reached.

## Settings

| Setting                                                        | For                                                                                    |
| -------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| `MEDI_OWNEREMAIL`                                              | The owner. In prod, Terraform's `owner_email`, or `alert_email` when that is empty     |
| `MEDI_RESEND_APIKEY`, `MEDI_DIGEST_FROM` and `MEDI_PUBLIC_URL` | The welcome email, sent as the daily email is. Without all three, none is sent (`off`) |
| `MEDI_CAIC_OWNEREMAIL`                                         | Who reads CAIC's full Regional Discussion whatever the page says                       |
| `MEDI_SMTP_ADDR`                                               | A local Mailpit instead of Resend; compose sets it, and the API refuses it in prod     |

## Architecture

- **Managing the list** (`apps/api/internal/invites`): `Service` lists, invites and removes over the `Store` and `Mailer` ports, and holds the welcome email's text. `caic.go` decides who reads CAIC's text, from the setting, the stored choices and the limit of 3 (`auth.MaxCAICReaders`). `apps/api/cmd/api/invites.go` has the routes and the owner check.
- **Web** (`apps/web/app/invites`): the list's view and its server actions, which send the session's token to the API.
- **Admin page** (`apps/web/app/admin`): `page.tsx` calls `ownerCheck` (`load.ts`, over `GET /me`) before it renders anything ([ADR-0220](../architecture/adr/0220-owner-pages-check-the-owner-first.md)). Each section is its own async component in its own Suspense boundary (`invites-section.tsx`); add later ones under Status. A section calls the API through `withOwnerApi` (`load.ts`). `app/invites/page.tsx` runs the same check and redirects to `/admin`. Both pages give the title "Admin | Medi" to the owner only (`ownerMetadata`), so anyone else's 404 doesn't name them.

- **Port** (`apps/api/internal/auth`): `InviteList` (`Find` and `MarkUsed`), `InviteID` (hex SHA-256 of the normalised email, the document ID) and `ErrInvitesUnavailable`. `Service.Me` asks the list after the token checks out, remembers a yes for `InviteCacheTTL` (60 seconds) and a no for `NotInvitedCacheTTL` (5 seconds), at most 1,000 emails. Requests for one email that arrive together share one lookup. When a lookup finds a `lastUsedOn` older than today (UTC), `Me` starts `MarkUsed` and answers without waiting for it. A failed write is logged with no email and tried again at the next lookup.
- **Adapter** (`apps/api/internal/auth/firestoreinvites`): Google's Go Firestore client ([ADR-0168](../architecture/adr/0168-invite-list-over-googles-go-firestore-client.md)). `Find`, `MarkUsed` (sets `lastUsedOn` on a document that exists, and never makes one), `SetReadsCAIC` (the same for `readsCaicDiscussion`), `Add` (writes `email`, `addedAt` and an empty `lastUsedOn`; leaves an invite that is already there as it is), `Remove`, `People` and `List`, its emails only (both an error past 3,000). 5 seconds for each, retries included. The API and the digest use Application Default Credentials, the `invite` command `GOOGLE_OAUTH_ACCESS_TOKEN`; the emulator gets the admin token `owner`. Errors hold only Firestore's status code, because its messages name the document, whose ID is the email's hash.
- **API wiring** (`apps/api/cmd/api/app.go`, `middleware.go`): the emulator when `FIRESTORE_EMULATOR_HOST` is set, otherwise Firestore with the metadata token. `ErrInvitesUnavailable` becomes 503 `invites_unavailable`.
- **Config** (`apps/api/internal/config`): reads `FIRESTORE_EMULATOR_HOST`. The API refuses to start with it unless it is local and the project starts with `demo-`, and refuses the Auth emulator without it.
- **Command** (`apps/api/cmd/invite`): checks every argument before it opens the store.
- **Rules** (`firestore.rules`, loaded by `firebase.json`): deny every client read and write.
- Tests: `apps/api/internal/auth/auth_test.go`, `apps/api/internal/auth/firestoreinvites/firestoreinvites_test.go` (a fake collection, Google's client over the fake server in `invitestest`, and a check of `firestore.rules`), `apps/api/internal/invites/invites_test.go` and `caic_test.go`, `apps/api/cmd/api/invites_test.go`, `apps/web/app/invites/*.test.ts`, `apps/web/app/admin/page.test.tsx`, `apps/api/cmd/invite/main_test.go`, `apps/api/cmd/api/me_test.go`, `apps/api/internal/config/config_test.go`. With the emulator up: `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/auth/firestoreinvites/` checks add, the day, the CAIC choice, list and remove, and that the rules refuse a client without admin rights.
