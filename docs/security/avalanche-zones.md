# Security: avalanche zones route

Covers `GET /avalanche/zones` on the Go API (MEDI-284): `apps/api/cmd/api/avalanche_zones.go`, `apps/api/internal/avalanche/zones.go` and `simplify.go`, and the map-layer call in `apps/api/internal/providers/nac`.

## Entry points

| Entry point                          | Who can reach it         | Authn/authz                                                        | Note                                                     |
| ------------------------------------ | ------------------------ | ------------------------------------------------------------------ | -------------------------------------------------------- |
| `GET /avalanche/zones`               | Invited, signed-in users | The shared sign-in check, then the per-user rate limit (60/minute) | No input; every user gets the same shared copy           |
| Outbound call to `api.avalanche.org` | Only the API process     | HTTPS, no credentials                                              | The map layer only; 15-second timeout; body cap of 16 MB |

## Mitigations in place

- The route takes no input, so a request can't choose what Medi asks avalanche.org.
- One shared copy for all users bounds outbound calls: at most one map-layer call every 30 minutes while avalanche.org answers, and at most one a minute while it fails, whatever the number of users or requests. Requests that arrive together wait for the one call.
- Memory is bounded: one copy of about 6,000 points (about 150 KB as JSON) for the recorded sample, replaced on each refresh.
- avalanche.org's `link` is kept only when it is an absolute `http` or `https` address. Names are returned as text in JSON; a client must render them as text.
- A copy older than 24 hours is never served, and each rating is checked against its expiry time on every request, so the map never shows an expired rating as today's.
- A failure answers with one fixed message and code (`source_unavailable`); the cause goes only to the server log.

## Open risks

| ID         | Risk                                                                                                                                                                 | Severity | Status | Owner | Mitigation / next step                                         |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | -------------------------------------------------------------- |
| R-MEDI-284 | A slow avalanche.org holds every request to this route for up to 15 seconds once each refresh is due, because the lock is held across the call. No other route waits | low      | open   | Andy  | Serve the old copy while a refresh runs, if the map feels slow |
