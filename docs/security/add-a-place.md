# Security: adding a place

Covers the add-place sheet and its server actions in `apps/web/app/areas/actions.ts` (MEDI-349, MEDI-664, MEDI-665, [ADR-0241](../architecture/adr/0241-save-on-one-screen.md), [ADR-0248](../architecture/adr/0248-nearby-places-are-added-one-at-a-time-after-the-save.md), [ADR-0387](../architecture/adr/0387-the-save-screen-says-official-or-custom.md)). The API routes behind them are in [place-registry.md](place-registry.md), [official-places.md](official-places.md) and [saved-areas.md](saved-areas.md).

## Entry points

| Entry point                                    | Who can reach it                  | Authn/authz                                                                       | Note                                                                                                                                        |
| ---------------------------------------------- | --------------------------------- | --------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `sharedPlacesAction`, `officialNearAction`     | Anyone who can reach the web site | `medi_session` cookie, sent by the server to the API; Next.js checks the `Origin` | The point is checked before the API is called                                                                                               |
| `addPlaceAction` (the place)                   | Anyone who can reach the web site | The same                                                                          | At most 3 elevations; an odd value is refused before any API call                                                                           |
| `addNearbyAction` (one nearby place, MEDI-665) | Anyone who can reach the web site | The same                                                                          | One place a post; its name, point and official place's ID are checked before any API call, and the API refuses an ID that isn't on its list |

## Mitigations in place

- **Every value from the browser is checked twice.** Names, points, place ids, kinds and elevations are checked on the web server, then by the API. The user comes only from the token.
- **The next page is Medi's own.** The address Done opens is built on the web server from the saved area's checked id and point, never from an address the browser sent.
- **Untrusted answers.** The official places come from Medi's own list, and are still checked: each field is read on its own, an answer with too many is refused, and React shows names as text.
- **A typed name stays private.** It names only the user's own area, and no other user sees it ([ADR-0355](../architecture/adr/0355-places-are-official-or-private.md)). For a custom place, the name field says the owner may see it when another user saves a spot within a mile ([R-MEDI-848-2](risks/R-MEDI-848-2.md)).
- **Bounded work.** One post makes at most 2 API requests, each with a timeout: the list of areas and the save; the list of areas and the official places near it; or the save alone for a nearby place. The 25-area cap and the per-user rate limit still hold.

## Open risks

| ID         | Risk                                                                                    | Severity | Status | Owner | Mitigation / next step                      |
| ---------- | --------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------- |
| R-MEDI-349 | One post of the save action could add up to 9 shared places and cost 9 location lookups | low      | closed | Andy  | Closed by MEDI-665: one post saves one area |
