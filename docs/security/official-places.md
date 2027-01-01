# Security: official places

Covers `GET /places/official` and the command `cmd/officialplaces` (MEDI-840, [ADR-0336](../architecture/adr/0336-official-places-in-a-checked-in-file.md)).

## Entry points

| Entry point                             | Who can reach it          | Authn/authz                                                              | Note                                                                                                                                  |
| --------------------------------------- | ------------------------- | ------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /places/official`                  | A signed-in, invited user | The sign-in middleware (ADR-0062) and the per-user rate limit (ADR-0093) | Three optional numbers in; answers public facts from a file built into the binary. No outside call, no database, nothing about a user |
| `cmd/officialplaces check`, run by hand | Someone with a checkout   | None: it holds no credential and is in no image or job                   | HTTPS to Nominatim, USGS, Open-Meteo and Photon through the clients the API uses                                                      |

## Mitigations in place

- **Checked input.** The point must be in range and the radius above 0 and at most 100. `NaN`, infinity and text are refused with 400.
- **Bounded work.** The list holds at most 500 places, so a request is one short loop and the whole answer is about 65 KB. The rate limit counts it.
- **Reviewed content.** The names change only by pull request. A test refuses control characters and text-direction marks. A client must still show names as text, never as HTML.
- **The command is polite and capped.** At most four free lookups an entry, plus Open-Meteo when USGS has no answer, one entry at a time with 1.5 seconds between them.
- **Outside text in the report.** Provider names and errors are cut to 400 characters on one line, without control characters, so they can't change the terminal. The command writes nothing back to the file.
