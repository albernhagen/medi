# Security: Claude's weather tools

Covers `find_place`, `get_forecast`, `get_snow_chances`, `get_weather_warnings` and `get_forecast_discussion` on `/mcp` (`apps/api/cmd/api/mcptools_weather.go`, `mcptools_places.go` and `mcptools_weather_words.go`, MEDI-832; [feature](../features/claude-weather-tools.md)). The endpoint's sign-in and limits are in [mcp-sign-in.md](mcp-sign-in.md).

## Entry points

| Entry point                                                        | Who can reach it                     | Authn/authz                                                      | Note                                                                                                             |
| ------------------------------------------------------------------ | ------------------------------------ | ---------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| The five tools, `/mcp`                                             | Claude, for a person who approved it | `/mcp`'s token and invite check, before any tool                 | 60 calls a minute per person. They only read. Every answer is one any invited person can get from the site       |
| Firestore documents `mcpOpenMeteoCalls/{YYYY-MM-DD}`               | Only the API process                 | Cloud Run's service account; `firestore.rules` deny every client | The day's Open-Meteo calls for Claude. A number, no user data. When it can't be read or written, no call is made |
| Outbound: Open-Meteo, USGS, OpenStreetMap, NWS, Environment Canada | The API                              | None sent                                                        | The site's own clients. No new host or credential                                                                |

## Mitigations in place

- **Claude can't use up the day's forecasts.** Every Open-Meteo call for a tool spends from one share, a quarter of the API's cap, counted in Firestore. A refusal there never stops a page's call.
- **Input is small and checked.** At most 10 places, 3 for chances. Coordinates, elevations, dates, numbers of days and a radius out of range are refused, and so is a state the list of official places doesn't cover. A name is only repeated in the answer, cut to 100 characters.
- **Outside words are data.** Place names, warnings and discussions lose their invisible characters, which could hide instructions. They come back in fields that name their source, and no weather tool can change anything.
- **Saved places stay private.** `find_place` returns only public places: map lookups and Medi's checked list of [official places](official-places.md). It never reads a place a person saved.
- **A source's own error text goes only to the log.** Claude gets one of a few fixed sentences.
- **One slow or broken place can't hold or stop the API.** A call answers within 45 seconds, looks up 4 places at a time, and turns a panic in a lookup into that place's failure.

## Open risks

- [R-MEDI-832](risks/R-MEDI-832.md): Claude can ask OpenStreetMap and USGS for many new points in a minute.
