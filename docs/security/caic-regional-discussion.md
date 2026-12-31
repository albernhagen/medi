# Security: CAIC Regional Discussion

Covers `GET /avalanche/discussion`, the setting and the Admin page's switch that pick the accounts, the outbound calls to CAIC's site (MEDI-84, [ADR-0068](../architecture/adr/0068-caic-regional-discussion-for-one-account.md), [ADR-0144](../architecture/adr/0144-caic-regional-discussion-for-named-accounts.md), [ADR-0239](../architecture/adr/0239-the-owner-picks-caic-readers-on-the-admin-page.md)) and the saved copies of the text (MEDI-677, [ADR-0257](../architecture/adr/0257-keep-caic-regional-discussions.md)): `apps/api/internal/invites/caic.go`, `apps/api/internal/providers/caic`, `regional.go`, `regional_history.go`, `robots.go` and `firestorediscussions` in `apps/api/internal/avalanche`, `apps/api/cmd/api/avalanchediscussion.go` and the web section in `apps/web/app/forecast/caic.tsx`.

## Entry points

| Entry point                                                 | Who can reach it                                                                        | Authn/authz                                                                            | Note                                                                                           |
| ----------------------------------------------------------- | --------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| `GET /avalanche/discussion`                                 | Signed-in callers                                                                       | Firebase ID token for an invited email (ADR-0062); the text only for at most 3 readers | 401 without a valid sign-in; a test checks every route                                         |
| `POST /invites/caic-discussion`                             | The owner                                                                               | Sign-in, then the owner check; 403 `not_owner` otherwise ([invites.md](invites.md))    | Turns the text on or off for one invited person; at most 3 readers                             |
| Outbound calls to `avalanche.state.co.us` (robots, `avid`)  | The API process only; the digest job stopped reading CAIC's site in MEDI-472 (ADR-0191) | HTTPS, no credentials; only for a reader, at a CAIC point                              | 15-second timeout; body caps 64 KB, 1 MB, 4 MB; at most one try an hour                        |
| Firestore documents `regionalDiscussions/{regionId}_{date}` | Only the API process                                                                    | Cloud Run's service account; `firestore.rules` deny every client                       | Written after a fetch from CAIC; read only through `savedDiscussion`, which no route calls yet |

## Credentials and settings

`MEDI_CAIC_OWNEREMAIL` is not a secret, but it names people, so it is never committed, logged or printed (the config error for a bad value leaves the value out). Tests and docs use example.com.

The owner's choices are in Firestore, as `readsCaicDiscussion` on each person's `invites` document.

## What is untrusted

CAIC's answers: the `message` HTML, titles, times, region ids and GeoJSON. A region id becomes part of a Firestore document ID, so the adapter refuses one that isn't a valid ID, such as one with a slash.

## Mitigations in place

- The account check is on the server, on the verified email from the sign-in check (`auth.UserFrom`, `auth.NormaliseEmail`): the setting names it, or the owner turned it on. Any other account gets `link_only` before CAIC is asked anything. Tests check that another account's answer has no text and that CAIC is never asked.
- At most 3 people read the text, the setting's and the owner's choices together. The API refuses to turn on a fourth, and counts again when someone reads, so a setting that grew later or two changes at the same moment can't let a fourth in.
- It fails closed. When the choices can't be read, or one isn't true or false, an account the setting doesn't name gets the link. The choices are remembered for at most 60 seconds.
- Turning someone on asks for a confirmation that names CAIC's terms. The confirmation is in the web page only: the API doesn't check that it was shown.
- No log line or error holds an email address when a choice changes or fails; tests check it.
- The digest has no reader for the discussion since MEDI-472 (ADR-0191): no email quotes it. A test in `apps/api/cmd/digest/regional_test.go` fails if the job's code reads CAIC's site again, and `apps/api/internal/digest/regional_test.go` checks no email has the text.
- The text has its own route, so the shared `GET /avalanche/forecast` answer never holds it. The route answers `Cache-Control: private, no-store`.
- `SanitizeHTML` keeps only basic tags and http(s) links on the API; the web server parses the HTML again into React elements and never sets it as HTML.
- The web server checks the answer's types, caps the text at 50,000 characters and drops a discussion sent with any status but `shown`.
- A saved copy has the same readers as the live text: `savedDiscussion` runs the same account check (`isCAICReader`) and refuses before the store is read. Tests cover another account, no sign-in and no reader at all.
- A saved copy holds the text after `SanitizeHTML`, and no email or user ID. A failed save is logged without the text.
- Saving asks CAIC nothing. One answer saves at most 50 copies, and the request waits at most 5 seconds for it.
- Outbound load is capped by the cache: robots.txt and the outlines once a day, the text at most once an hour, a failure once an hour. A refusal or a robots.txt rule pauses every request for a day.
- A non-200 is logged by status only, with no body.

## Open risks

| ID          | Risk                                                                                                                  | Likelihood | Status   | Owner | Next step                                                                                                                                                                                                                                             |
| ----------- | --------------------------------------------------------------------------------------------------------------------- | ---------- | -------- | ----- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-84   | CAIC's terms prohibit automated reading; CAIC may revoke the API's access, which could block the IP for every request | low        | accepted | Andy  | Accepted by Andy on 2026-12-26 for Andy's own account and on 2026-12-30 for one second account (ADR-0144). A third needs Andy's word again: the Admin page asks for it before it turns anyone on (ADR-0239). The link stays for everyone              |
| R-MEDI-84-2 | Whoever controls `MEDI_CAIC_OWNEREMAIL` decides who sees the text; a wrong value shows it to another account          | low        | open     | Andy  | Set it only in Secret Manager, never in the repo; at most 3 accounts                                                                                                                                                                                  |
| R-MEDI-607  | Whoever takes over the owner's Google account can choose who reads the text                                           | low        | open     | Andy  | At most 3 readers, only from the invite list, and the Admin page shows them. Two-step sign-in on that account is the control, as for R-MEDI-362                                                                                                       |
| R-MEDI-677  | Medi keeps CAIC's text for good, which CAIC may object to more than a one-day cache                                   | low        | accepted | Andy  | Andy chose on 2026-12-30 to save it for the named accounts; since ADR-0239 a visit by someone the owner turned on saves it too. Read it only through `savedDiscussion`; if CAIC objects, follow [the runbook](../runbooks/delete-caic-discussions.md) |
