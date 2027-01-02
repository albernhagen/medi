# Security: snow map routes

Covers `GET /snow/map/{layer}/{z}/{x}/{y}` and `GET /snow/map/point` in the Go API (MEDI-809): `apps/api/cmd/api/snowmap.go`, `apps/api/internal/snowmap` and `apps/api/internal/providers/nohrsc`. What they do: [snow map](../features/snow-map.md).

## Entry points

| Entry point                                      | Who can reach it                     | Authn/authz                                                           | Note                                                      |
| ------------------------------------------------ | ------------------------------------ | --------------------------------------------------------------------- | --------------------------------------------------------- |
| `GET /snow/map/{layer}/{z}/{x}/{y}`              | Signed-in, invited users             | Firebase ID token for an invited email, the one middleware (ADR-0062) | One of two words and three numbers in; a PNG out          |
| `GET /snow/map/point`                            | Signed-in, invited users             | The same                                                              | Two numbers in                                            |
| Claude's `get_estimated_snow` on `/mcp`          | Claude, for a person who approved it | `/mcp`'s token and invite check                                       | 1 to 10 points a call ([tools](claude-snowpack-tools.md)) |
| Outbound calls to `mapservices.weather.noaa.gov` | Only the API process                 | HTTPS, no credentials                                                 | 5-second timeout, at most 2 at once and 5,000 a UTC day   |

## Mitigations in place

- Both routes are on the `signedIn` group, behind the per-user rate limit. The every-route test fails if one answers without a token.
- The layer, zoom, tile number and point are checked before any outbound call. The host and paths are fixed, and only checked numbers go into the address. A redirect off HTTPS is refused.
- NOAA's answer is untrusted. A picture is passed on only when it starts as a PNG of exactly 1024 by 1024 pixels, as `image/png` with `nosniff`, so an HTML error page can't reach the browser. Bodies are capped at 4 MB for a picture and 1 MB for JSON.
- Memory is bounded: 32 MB of pictures and 2,000 point answers.
- NOAA sees Medi's server and the tile or the rounded point, never who asked. The provider's errors leave the point out of the log. The caller gets only `source_failed`.

## Open risks

- [R-MEDI-809](risks/R-MEDI-809.md): one person, or their Claude, can use up the day's calls to NOAA.
