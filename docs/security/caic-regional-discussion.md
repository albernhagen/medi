# Security: CAIC Regional Discussion

Covers `GET /avalanche/discussion`, the setting that names the accounts and the outbound calls to CAIC's site (MEDI-84, [ADR-0068](../architecture/adr/0068-caic-regional-discussion-for-one-account.md), [ADR-0144](../architecture/adr/0144-caic-regional-discussion-for-named-accounts.md)): `apps/api/internal/providers/caic`, `apps/api/internal/avalanche/regional.go` and `robots.go`, `apps/api/cmd/api/avalanchediscussion.go`, the digest's `apps/api/cmd/digest/regional.go` (MEDI-177) and the web section in `apps/web/app/forecast/caic.tsx`.

## Entry points

| Entry point                                                | Who can reach it                                                                       | Authn/authz                                                                                | Note                                                                    |
| ---------------------------------------------------------- | -------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------- |
| `GET /avalanche/discussion`                                | Signed-in callers                                                                      | Firebase ID token for an invited email (ADR-0062); the text only for the named accounts    | 401 without a valid sign-in; a test checks every route                  |
| Outbound calls to `avalanche.state.co.us` (robots, `avid`) | The API process, and the digest job while it writes a named account's email (ADR-0102) | HTTPS, no credentials; only for a named account, at a CAIC point, with the setting present | 15-second timeout; body caps 64 KB, 1 MB, 4 MB; at most one try an hour |

## Credentials and settings

`MEDI_CAIC_OWNEREMAIL` is not a secret, but it names people, so it is never committed, logged or printed (the config error for a bad value leaves the value out). Tests and docs use example.com.

## What is untrusted

CAIC's answers: the `message` HTML, titles, times and GeoJSON.

## Mitigations in place

- The account check is on the server: the handler compares the setting with the verified email from the sign-in check (`auth.UserFrom`, `auth.NormaliseEmail`). Any other account, or no setting, gets `link_only` before any service is called; the service is not even built without the setting. Tests check that another account's answer has no text and that CAIC is never asked.
- The digest does the same check in `digest.Service`: the text goes only into the email whose recipient is named, and is added to a copy of the shared forecast. Tests send to three recipients and check that only the named ones' emails have the text, and that nobody named or no reader means no one has it.
- The text has its own route, so the shared `GET /avalanche/forecast` answer never holds it. The route answers `Cache-Control: private, no-store`.
- `SanitizeHTML` keeps only basic tags and http(s) links on the API; the web server parses the HTML again into React elements and never sets it as HTML.
- The web server checks the answer's types, caps the text at 50,000 characters and drops a discussion sent with any status but `shown`.
- Outbound load is capped by the cache: robots.txt and the outlines once a day, the text at most once an hour, a failure once an hour. A refusal or a robots.txt rule pauses every request for a day. The digest has its own cache and pause in memory, not shared with the API: a run makes at most three requests, however many named accounts it writes to, and each account gets at most one digest a day.
- A non-200 is logged by status only, with no body.

## Open risks

| ID          | Risk                                                                                                                  | Likelihood | Status   | Owner | Next step                                                                                                                                                                      |
| ----------- | --------------------------------------------------------------------------------------------------------------------- | ---------- | -------- | ----- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| R-MEDI-84   | CAIC's terms prohibit automated reading; CAIC may revoke the API's access, which could block the IP for every request | low        | accepted | Andy  | Accepted by Andy on 2026-12-26 for Andy's own account and on 2026-12-30 for one second account (ADR-0144). Naming a third needs Andy's word again; the link stays for everyone |
| R-MEDI-84-2 | Whoever controls `MEDI_CAIC_OWNEREMAIL` decides who sees the text; a wrong value shows it to another account          | low        | open     | Andy  | Set it only in Secret Manager, never in the repo; at most 3 accounts                                                                                                           |
