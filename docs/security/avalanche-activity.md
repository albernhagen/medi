# Security: avalanche activity

Covers the stored avalanche reports (MEDI-690, [ADR-0287](../architecture/adr/0287-stored-avalanche-reports.md), [feature](../features/avalanche-activity.md)) and their map (MEDI-692, [ADR-0338](../architecture/adr/0338-avalanche-map-from-season-lists.md)): `apps/api/internal/avalanchelog`, `apps/api/internal/providers/avcan/submissions.go`, `avalancheactivity.go` and `avalanchemap.go` in `apps/api/cmd/api`, and the web app's "Recent reports nearby" block (MEDI-693, MEDI-764). CAIC's avalanches and field reports, which only some accounts get, are in [caic-regional-discussion.md](caic-regional-discussion.md).

## Entry points

| Entry point                                                | Who can reach it                      | Authn/authz                                                                                | Note                                                                                                 |
| ---------------------------------------------------------- | ------------------------------------- | ------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------- |
| `GET /avalanche/activity`, `GET /avalanche/map`            | Signed-in callers                     | Firebase ID token for an invited email (ADR-0062), then the per-user rate limit (ADR-0093) | 401 without a valid sign-in; a test checks every route                                               |
| `recentAvalanchesAction` (Next.js server action)           | Anyone who can post to the web server | The session cookie's token, sent to the API; no token goes to sign-in                      | Takes a point, a time zone and 7 or 30 from the browser and checks each; anything else makes no call |
| Outbound call to `api.avalanche.ca/min/submissions`        | The API and the digest job            | HTTPS, no credentials                                                                      | All of Canada by date; 15-second timeout; 8 MB body cap; 5,000 item cap                              |
| `avalancheReports`, `avalancheSources`, `avalancheSeasons` | The API and the digest job            | Service account; `firestore.rules` deny every client                                       | The emulator test checks a client's read, write and delete                                           |

## What is untrusted

Every report is written by a stranger. Its title, region and text can hold HTML, script, links or a person's name, and its position and day can be wrong.

## Mitigations in place

- **The poster.** The username, user ID and photos have no field in the Go types, so they are dropped while decoding. Tests check the records, the answer and the logs. A name a poster types into the text is kept, as on Avalanche Canada's own page.
- **On the Areas map** (MEDI-695) a report's text does reach the browser, for the card. It is shown as plain text ([areas map](areas-map.md)).
- **On the area page** (MEDI-764) a report's title, zone, text and CAIC's word for a sign's strength reach the browser. The web server cuts them (title 1,000 characters, zone 200, text 20,000, strength 100), React renders them as text, never as HTML, and tests put tags in them and check they come out escaped. At most 200 reports. Links must be https. A saved area's [kept page](../features/offline-pages.md) holds these words on the device until sign-out, as it does the rest of the page.
- **Log lines** hold counts and dates, never a report's text.
- **Document IDs.** A report's ID must be letters, digits and hyphens before it goes into one.
- **Sizes.** Titles are cut at 1,000 bytes and texts at 20,000. A report keeps at most 20 avalanches and 20 codes in a list, and 100 bytes of each avalanche's original codes of one kind. The largest report is then about 250 KB of JSON. When a page of reports is over the 1 MB cap on a Firestore answer, the store asks for half as many, so large reports can't make the routes fail.
- **Outbound calls.** Callers can't multiply them: at most one collection every 30 minutes, of at most 3 calls, whatever the traffic, and one try a minute while the source fails. The lease holds this across processes. The point never leaves Medi.
- **Reads.** A point north of 85 degrees, where many degree cells would fit in the circle, reads nothing. One cell reads at most 2,000 reports.
- **The map.** One request reads at most 536 documents, or 1,537 with field reports ([ADR-0970](../architecture/adr/0970-field-reports-in-the-maps-season-lists.md)), whatever its box, days and filters; all of them, and `include`, are checked before anything is read. At most two answers are made at a time, and 50 are kept in memory, of at most about 1 MB each, or 2 MB with field reports, because an avalanche's text is cut at 1,000 bytes there and a field report's at 500. The kept answers are apart for CAIC's readers, and the account is checked on every request.
- **Field reports on the map** (MEDI-813) come from the same lists and reads as its avalanches, so the same `Access` check covers them. Tests compare another account's answer, byte for byte, with one from a log without CAIC.
- **Hiding.** An empty or partly unreadable answer hides nothing, so a broken answer can't empty the log. A complete-looking but short one can hide reports; they show again when they are back.
- **Samples stay out of prod.** The product has no setting for them ([ADR-0285](../architecture/adr/0285-mock-data-comes-from-a-proxy.md)). Only two test tools hold them: the stand-in for Avalanche Canada's site, and `mockseed`, which writes only to local emulators of a `demo-` project. A test fails if another command includes them.

## Open risks

| ID           | Risk                                                                                                                                                                                                                                                                    | Severity | Status | Owner | Mitigation / next step                                                                                                                    |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-690   | A report its poster removed stays stored, though hidden. Whether to erase it is Andy's decision                                                                                                                                                                         | low      | open   | Andy  | Decide between hiding and erasing                                                                                                         |
| R-MEDI-690-2 | The older shape's field names and values were checked against real answers for 2024-01-01 to 2024-01-08 only (MEDI-822). If earlier years use other names or values, those avalanches are stored with that size, trigger, aspect, elevation or problem empty or unknown | low      | open   | Andy  | Compare an older answer from before 2024 with `OlderAvalanche` and the code tables in `avcanlog.go`; after a fix, raise `backfillVersion` |

- [R-MEDI-692](risks/R-MEDI-692.md): one client can make the map read many Firestore documents.
