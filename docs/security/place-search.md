# Security: place search route

Covers `GET /places/search` in the Go API (MEDI-283, ADR-0114): `apps/api/cmd/api/places.go`, `apps/api/internal/places` and `apps/api/internal/providers/photon`.

## Entry points

In short:

- **Entry point:** Place search (`GET /places/search`, ADR-0114)
- **Who can reach it:** Same as the Go API ([go-api.md](go-api.md))
- **Authn/authz:** Same as the Go API ([go-api.md](go-api.md))
- **Note:** Calls Photon (`photon.komoot.io`) over HTTPS without a key with what the user typed; 24-hour cache per query, 3-second timeout and body cap but no daily cap (R-MEDI-283)

In detail:

| Entry point                          | Who can reach it         | Authn/authz                                                           | Note                                                                                             |
| ------------------------------------ | ------------------------ | --------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| `GET /places/search`                 | Signed-in, invited users | Firebase ID token for an invited email, the one middleware (ADR-0062) | Free text in, 2 to 80 characters; at most one outbound call per new normalised query in 24 hours |
| Outbound calls to `photon.komoot.io` | Only the API process     | HTTPS, no credentials; Medi's provider User-Agent                     | 3-second timeout; 1 MB body cap; redirects off HTTPS refused                                     |

## Mitigations in place

- The route is on the `signedIn` group, behind the per-user rate limit; the every-route test fails if it answers without a token, and a handler test checks a signed-out request makes no outbound call.
- The query is checked before any outbound call: valid UTF-8, 2 to 80 characters after spaces are collapsed. It goes to Photon only as a `url.Values` parameter, so it can't add parameters or change the host. `limit` sent to Photon is fixed at 20.
- A typed latitude and longitude pair never leaves the API.
- The cache bounds outbound calls: each normalised query once a day per instance, at most 1,000 entries, failures kept 30 seconds, and requests that arrive together share one call.
- Photon's answer is untrusted: the body is capped and must decode as JSON, features without a point are skipped, coordinates must be in range, places outside the US and Canada are dropped, and only five of its fields reach the client. It can't mark a place as official: `official` and `placeId` come only from the list built into the API (MEDI-844). Names and regions are plain text that a client must show as text, never as HTML.
- The 503 body is a fixed message, and an answer without the map's results says only `mapUnavailable`. The provider error goes only to the server log, without the request URL, so what a user typed is not logged. An error body from Photon is logged to at most 512 bytes.

## Deploy

The Terraform in `infra/` sets no outbound host limit on the API's Cloud Run service (no VPC connector, egress setting or firewall rule), so the API can reach `photon.komoot.io` as it reaches the other providers. Nothing in `infra/` changes.

## Open risks

| ID         | Risk                                                                                                                                                                                                                                                                                | Severity | Status | Owner | Mitigation / next step                                                                            |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------- |
| R-MEDI-283 | Denial of service on the source: Photon's public instance asks for fair use and may throttle Medi's IP. A user typing many new queries costs one call each, up to 140 a minute per user; one API process stops at 2,000 calls a UTC day, but each Cloud Run instance counts its own | low      | open   | Andy  | Lower `MaxProviderCallsPerDay` if logs show heavy use; move to another Photon server if throttled |
| R-MEDI-283 | Denial of service on the source: Photon's public instance asks for fair use and may throttle Medi's IP. A user typing many new queries costs one call each, up to 140 a minute per user; one API process stops at 2,000 calls a UTC day, but each Cloud Run instance counts its own | low      | open   | Andy  | Lower `MaxProviderCallsPerDay` if logs show heavy use; move to another Photon server if throttled |
| R-MEDI-283 | Denial of service on the source: Photon's public instance asks for fair use and may throttle Medi's IP. A user typing many new queries costs one call each, up to 140 a minute per user; one API process stops at 2,000 calls a UTC day, but each Cloud Run instance counts its own | low      | open   | Andy  | Lower `MaxProviderCallsPerDay` if logs show heavy use; move to another Photon server if throttled |
