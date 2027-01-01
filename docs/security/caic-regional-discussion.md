# Security: CAIC Regional Discussion and avalanches

Covers `GET /avalanche/discussion`, the setting and the Admin page's switch that pick the accounts, the outbound calls to CAIC's site (MEDI-84, [ADR-0068](../architecture/adr/0068-caic-regional-discussion-for-one-account.md), [ADR-0144](../architecture/adr/0144-caic-regional-discussion-for-named-accounts.md), [ADR-0239](../architecture/adr/0239-the-owner-picks-caic-readers-on-the-admin-page.md)) and the saved copies of the text (MEDI-677, [ADR-0257](../architecture/adr/0257-keep-caic-regional-discussions.md)): `apps/api/internal/invites/caic.go`, `apps/api/internal/providers/caic`, `regional.go`, `regional_history.go`, `robots.go` and `firestorediscussions` in `apps/api/internal/avalanche`, `apps/api/cmd/api/avalanchediscussion.go` and the web section in `apps/web/app/forecast/caic.tsx`.

It also covers CAIC's reported avalanches in `GET /avalanche/activity` and `GET /avalanche/map`, and its field reports in the first of the two (MEDI-763, [ADR-0357](../architecture/adr/0357-caic-field-reports-beside-its-avalanches.md); MEDI-691, [ADR-0327](../architecture/adr/0327-caic-avalanches-stored-for-its-readers.md); MEDI-692, [ADR-0338](../architecture/adr/0338-avalanche-map-from-season-lists.md); [feature](../features/avalanche-activity.md)): `apps/api/internal/avalanchelog/caiclog`, `paged.go` and `firestorelog` in `apps/api/internal/avalanchelog`, and `avalancheactivity.go` and `avalanchemap.go` in `apps/api/cmd/api`. The rest of those routes is in [avalanche-activity.md](avalanche-activity.md).

## Entry points

| Entry point                                                                                                                  | Who can reach it                                                                        | Authn/authz                                                                            | Note                                                                                                         |
| ---------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| `GET /avalanche/discussion`                                                                                                  | Signed-in callers                                                                       | Firebase ID token for an invited email (ADR-0062); the text only for at most 3 readers | 401 without a valid sign-in; a test checks every route                                                       |
| Claude's `get_regional_discussion` and `list_nearby_avalanches` on `/mcp`                                                    | Claude, for a person who approved it                                                    | `/mcp`'s token and invite check, then the same readers                                 | [claude-avalanche-tools.md](claude-avalanche-tools.md)                                                       |
| `POST /invites/caic-discussion`                                                                                              | The owner                                                                               | Sign-in, then the owner check; 403 `not_owner` otherwise ([invites.md](invites.md))    | Turns the text on or off for one invited person; at most 3 readers                                           |
| Outbound calls to `avalanche.state.co.us` (robots, `avid`)                                                                   | The API process only; the digest job stopped reading CAIC's site in MEDI-472 (ADR-0191) | HTTPS, no credentials; only for a reader, at a CAIC point                              | 15-second timeout; body caps 64 KB, 1 MB, 4 MB; at most one try an hour                                      |
| `GET /avalanche/activity`, `GET /avalanche/map`                                                                              | Signed-in callers                                                                       | The same sign-in; CAIC's records only for the same readers                             | For anyone else the answer is the same as without CAIC                                                       |
| Outbound calls to `api.avalanche.state.co.us` (robots, avalanches, field reports)                                            | The API process only                                                                    | HTTPS, no credentials; only with `MEDI_CAIC_COLLECT` on                                | 15-second timeout; body caps 64 KB, 8 MB, 4 MB; at most one collection every 30 minutes, of at most 17 calls |
| Firestore documents `avalancheReports/caic_{id}`, `avalancheSeasons/caic_{year}`, `avalancheSources/caic` and `caic_reports` | Only the API process                                                                    | Cloud Run's service account; `firestore.rules` deny every client                       | Read only through `avalanchelog.Access`                                                                      |
| Firestore documents `regionalDiscussions/{regionId}_{date}`                                                                  | Only the API process                                                                    | Cloud Run's service account; `firestore.rules` deny every client                       | Written after a fetch from CAIC; read only through `savedDiscussion`, which no route calls yet               |

## Credentials and settings

`MEDI_CAIC_OWNEREMAIL` is not a secret, but it names people, so it is never committed, logged or printed (the config error for a bad value leaves the value out). Tests and docs use example.com.

The owner's choices are in Firestore, as `readsCaicDiscussion` on each person's `invites` document.

`MEDI_CAIC_COLLECT` is a plain setting, on in prod. The collector never reads `MEDI_CAIC_OWNEREMAIL`, its secret or the choices: `caiclog` and `avalanchelog` may not depend on the packages that hold them, and a test checks that. If collecting ever moves to a job of its own, that job must get no access to the secret.

## What is untrusted

CAIC's answers: the `message` HTML, titles, times, region ids and GeoJSON. A region id becomes part of a Firestore document ID, so the adapter refuses one that isn't a valid ID, such as one with a slash.

The avalanches and field reports too: an observer's words, which can be HTML, wrong dates and places, an address to link to, and an ID that becomes part of a document ID.

## Mitigations in place

- The account check is on the server, on the verified email from the sign-in check (`auth.UserFrom`, `auth.NormaliseEmail`): the setting names it, or the owner turned it on. Any other account gets `link_only` before CAIC is asked anything. The route and Claude's tool run it in the same function, `regionalDiscussionFor`. Tests check that another account's answer has no text and that CAIC is never asked.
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

For the avalanches and field reports:

- **Field reports are stored as CAIC's too,** with the source `caic`, so every rule below covers them. Tests check that another account gets none and that none is counted.
- **The account check** is `isCAICReader` too, on the server, for the routes and for Claude's `list_nearby_avalanches`. It fails closed in the same way.
- **CAIC is out unless asked for.** `avalanchelog.Access` goes into the store's query, and its zero value leaves CAIC out. `GET /avalanche/reports`, the AI summary and the daily email pass the zero value. In Firestore the field a query looks at starts with `caic_` for CAIC's, so another account's query can't match one. The map's season lists are apart for each source, and the store returns neither CAIC's list nor a CAIC report's text without access. The filter comes before the counts. An answer kept in memory for a reader is never given to another account.
- **No trace for others.** Tests compare another account's answer, byte for byte, with one from a store that never heard of CAIC, for an account that isn't a reader, for no reader at all, and when the choices can't be read. An error on CAIC's state is only logged for them. Claude's tool adds one sentence near Colorado: some records are limited. It is the same whether there are any or not ([ADR-0345](../architecture/adr/0345-avalanche-tools-for-claude.md)). A read near Colorado can take longer while Medi collects, for every account.
- **No shared cache.** The answer has `Cache-Control: private, no-store`.
- **CAIC's wishes.** Robots.txt is read before every collection. Requests are 2 seconds apart. Two collections start at least 30 minutes apart, also when the first failed or its process stopped. A 401, 403, 429 or robots.txt rule for either feed stops every collection, in every process and after a restart, until a person clears `blockedAt`. The map's season lists are still made from the stored reports, which asks CAIC nothing; the [runbook](../runbooks/caic-readers.md) deletes them after the reports.
- **Untrusted values.** Texts are cut (20,000 bytes, weak layers at 2,000, an area at 1,000, a code at 100) and are plain text, never HTML: a field report's HTML loses its tags, scripts and invisible characters before it is stored. An ID must be letters, digits and hyphens. A link must be https without a user name, or it becomes CAIC's site. The observer's names, their organization and route, CAIC's staff comments and photos have no field in the Go types, so they are dropped while decoding. Tests with made-up values look for them in the records, the answers and the logs. A name typed into the words stays, as on CAIC's page. A place CAIC hides on purpose is marked as approximate.
- **Logs** hold counts, page numbers and days, never a record's words or an email.
- **No real record in the repository.** The samples are invented.

## Open risks

| ID          | Risk                                                                                                                  | Likelihood | Status   | Owner | Next step                                                                                                                                                                                                                                             |
| ----------- | --------------------------------------------------------------------------------------------------------------------- | ---------- | -------- | ----- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-84   | CAIC's terms prohibit automated reading; CAIC may revoke the API's access, which could block the IP for every request | low        | accepted | Andy  | Accepted by Andy on 2026-12-26 for Andy's own account and on 2026-12-30 for one second account (ADR-0144). A third needs Andy's word again: the Admin page asks for it before it turns anyone on (ADR-0239). The link stays for everyone              |
| R-MEDI-84-2 | Whoever controls `MEDI_CAIC_OWNEREMAIL` decides who sees the text; a wrong value shows it to another account          | low        | open     | Andy  | Set it only in Secret Manager, never in the repo; at most 3 accounts                                                                                                                                                                                  |
| R-MEDI-677  | Medi keeps CAIC's text for good, which CAIC may object to more than a one-day cache                                   | low        | accepted | Andy  | Andy chose on 2026-12-30 to save it for the named accounts; since ADR-0239 a visit by someone the owner turned on saves it too. Read it only through `savedDiscussion`; if CAIC objects, follow [the runbook](../runbooks/delete-caic-discussions.md) |

- [R-MEDI-691](risks/R-MEDI-691.md): CAIC's terms prohibit reading and keeping its avalanches; accepted by Andy for CAIC's readers.
- [R-MEDI-763](risks/R-MEDI-763.md): the field reports' words for signs of instability aren't all known.
- [R-MEDI-691-2](risks/R-MEDI-691-2.md): the feed has no documentation, so some codes may not be known.
- [R-MEDI-607](risks/R-MEDI-607.md): whoever takes over the owner's Google account can choose who reads the text.
