# Security: Claude's snowpack tools

Covers `get_snowpack`, `get_snow_season`, `list_snow_stations` and `get_estimated_snow` on `/mcp` (`apps/api/cmd/api/mcptools_snowpack.go`, MEDI-833, and `mcptools_snowmap.go`, MEDI-837; [feature](../features/claude-snowpack-tools.md)). The endpoint's sign-in and limits are in [mcp-sign-in.md](mcp-sign-in.md).

## Entry points

| Entry point             | Who can reach it                     | Authn/authz                                      | Note                                                                                                                                            |
| ----------------------- | ------------------------------------ | ------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| The four tools, `/mcp`  | Claude, for a person who approved it | `/mcp`'s token and invite check, before any tool | 60 calls a minute per person. They only read, and return public snow data, nothing about the person                                             |
| Outbound: snow stations | The API                              | None sent                                        | The site's own clients for SNOTEL, British Columbia and Alberta. No new host, credential or stored data                                         |
| Outbound: NOAA          | The API                              | None sent                                        | `get_estimated_snow` only, through the [snow map's](snow-map.md) own client, with its memory, its 2 calls at once and its 5,000 calls a UTC day |

## Mitigations in place

- **Input is small and checked.** At most 10 places a call. Coordinates out of range and distances over 50 miles are refused before any outside call. A name is only repeated in the answer, cut to 100 characters, and is never logged.
- **The sources' caches and daily caps hold.** The tools call the services the site calls, so a station already read in the last hour costs nothing.
- **One slow or broken source can't hold or stop the API.** `get_snowpack` and `get_estimated_snow` answer within 25 seconds, and a panic in one of their lookups becomes that place's failure.
- **A source's own error text goes only to the log.** Claude gets one of a few fixed sentences.
- **Station names are outside text** from government sources. They are returned as plain data fields, and none of these tools can write or change anything.

## Open risks

- [R-MEDI-809](risks/R-MEDI-809.md): one person, or their Claude, can use up the day's calls to NOAA.
- [R-MEDI-833](risks/R-MEDI-833.md): Claude can ask the snow sources for more in a minute than the site can.
