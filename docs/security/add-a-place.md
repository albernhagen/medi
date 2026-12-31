# Security: adding a place

Covers the add-place sheet and its server actions in `apps/web/app/areas/actions.ts` (MEDI-349, MEDI-664, [ADR-0241](../architecture/adr/0241-save-on-one-screen.md)). The API routes behind them are in [place-registry.md](place-registry.md), [nearby-stations-and-places.md](nearby-stations-and-places.md) and [saved-areas.md](saved-areas.md).

## Entry points

| Entry point                                  | Who can reach it                  | Authn/authz                                                                       | Note                                                                                                                                                                  |
| -------------------------------------------- | --------------------------------- | --------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `sharedPlacesAction`, `placesAroundAction`   | Anyone who can reach the web site | `medi_session` cookie, sent by the server to the API; Next.js checks the `Origin` | The point is checked before the API is called                                                                                                                         |
| `addPlaceAction` (the place and ticked ones) | Anyone who can reach the web site | The same                                                                          | At most 8 nearby places and 3 elevations; an odd value is refused before any API call. The screen sends no nearby places since MEDI-664, but a made-up post still can |

## Mitigations in place

- **Every value from the browser is checked twice.** Names, points, place ids, kinds and elevations are checked on the web server, then by the API. The user comes only from the token.
- **The next page is Medi's own.** The redirect after a save is built from the saved area's checked id and point, never from an address the browser sent.
- **Untrusted answers.** Shared places are named by other users. Each field is checked, at most 5 are kept, and React shows names as text.
- **A typed name stays private.** It names only the user's own area. A new shared place takes the location lookup's name ([ADR-0217](../architecture/adr/0217-shared-places-take-the-lookups-name.md)). On a shared place, only the user's area is renamed, with the id the API gave it in the same save. The name field says only the user sees it.
- **Bounded work.** One save makes at most 19 API requests (8 nearby places and a rename), each with a timeout. The 25-area cap and the per-user rate limit still hold.

## Open risks

| ID         | Risk                                                                                                               | Severity | Status | Owner | Mitigation / next step                      |
| ---------- | ------------------------------------------------------------------------------------------------------------------ | -------- | ------ | ----- | ------------------------------------------- |
| R-MEDI-349 | One post of the save action can add up to 9 shared places and cost 9 location lookups, so a loop costs more a post | low      | open   | Andy  | The per-user rate limit and the 25-area cap |
