# Security: Avalanche Canada public reports

Covers `GET /avalanche/reports` (MEDI-77, [ADR-0065](../architecture/adr/0065-avalanche-canada-public-reports.md), [ADR-0361](../architecture/adr/0361-public-reports-stream-with-the-nearby-block.md)): `apps/api/internal/avalanche/reports.go`, `apps/api/cmd/api/avalanchereports.go` and their place in the "Field reports" list, `apps/web/app/forecast/recent-avalanches-view.tsx`.

The route reads Medi's stored reports. The outbound call and the store are in [avalanche-activity.md](avalanche-activity.md).

## Entry points

| Entry point              | Who can reach it  | Authn/authz                                       | Note                                                   |
| ------------------------ | ----------------- | ------------------------------------------------- | ------------------------------------------------------ |
| `GET /avalanche/reports` | Signed-in callers | Firebase ID token for an invited email (ADR-0062) | 401 without a valid sign-in; a test checks every route |

## What is untrusted

Every report is written by a stranger. Its title and comments can hold HTML, script, links or a person's name.

## Mitigations in place

- The poster's `userID` and `username` have no field in the Go struct, so they are dropped while the answer is decoded: they are never stored, logged or returned. Photos are left out the same way. The `caught` count is stored but not in this answer. A test checks the answer and the logs for them.
- Log lines about the reports never hold a report's text: a skipped item is logged as a count only.
- The point never goes to Avalanche Canada: Medi asks for the whole country by date. On this route only a Canadian point (by its offline time zone) causes a call.
- One collection a day, by the alerts job, with at most 3 tries. Callers start none, so they can't multiply outbound calls.
- A non-200 is a failure, logged with at most 512 bytes of its body, answered with the fixed `source_failed` code.
- The web server checks each report's types and lengths (title up to 1,000 characters, comments up to 20,000, at most 20 reports) and leaves out a report that fails. React renders titles and comments as text, never as HTML; a test puts script and image tags in them and checks they come out escaped.

## Open risks

None new. The route shares R3 (no rate limit before a public deploy) in [go-api.md](go-api.md).
