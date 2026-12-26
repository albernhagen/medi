# Security: Avalanche Canada public reports

Covers `GET /avalanche/reports` and its outbound call to Avalanche Canada's Mountain Information Network (MEDI-77, [ADR-0065](../architecture/adr/0065-avalanche-canada-public-reports.md)): `apps/api/internal/providers/avcan/submissions.go`, `apps/api/internal/avalanche/reports.go`, `apps/api/cmd/api/avalanchereports.go` and the web section in `apps/web/app/forecast/reports.tsx`.

## Entry points

| Entry point                                         | Who can reach it     | Authn/authz                                       | Note                                                                       |
| --------------------------------------------------- | -------------------- | ------------------------------------------------- | -------------------------------------------------------------------------- |
| `GET /avalanche/reports`                            | Signed-in callers    | Firebase ID token for an invited email (ADR-0062) | 401 without a valid sign-in; a test checks every route                     |
| Outbound call to `api.avalanche.ca/min/submissions` | Only the API process | HTTPS, no credentials                             | All of Canada for 7 days; 15-second timeout; 8 MB body cap; 5,000 item cap |

## What is untrusted

Every report is written by a stranger. Its title and comments can hold HTML, script, links or a person's name.

## Mitigations in place

- The poster's `userID` and `username` have no field in the Go struct, so they are dropped while the answer is decoded: they are never cached, logged or returned. Photos and the `caught` and `incident` counts are left out the same way. A test checks the answer and the logs for them.
- Log lines about the reports never hold a report's text: a skipped item is logged as a count only.
- The point never goes to Avalanche Canada: Medi asks for the whole country once and filters in memory. Only a Canadian point (by its offline time zone) causes a call.
- One cached list for 30 minutes, with simultaneous requests sharing one fetch, so callers can't multiply outbound calls (a failure is retried after 1 minute).
- A non-200 is a failure, logged with at most 512 bytes of its body, answered with the fixed `source_failed` code.
- The web server checks each report's types and lengths (title up to 1,000 characters, comments up to 20,000, at most 20 reports) and leaves out a report that fails. React renders titles and comments as text, never as HTML; a test puts script and image tags in them and checks they come out escaped.

## Open risks

None new. The route shares R3 (no rate limit before a public deploy) in the [threat model](threat-model.md).
