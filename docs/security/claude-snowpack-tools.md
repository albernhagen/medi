# Security: Claude's snowpack tools

Covers `get_snowpack`, `get_snow_season` and `list_snow_stations` on `/mcp` (`apps/api/cmd/api/mcptools_snowpack.go`, MEDI-833; [feature](../features/claude-snowpack-tools.md)). The endpoint's sign-in and limits are in [mcp-sign-in.md](mcp-sign-in.md).

## Entry points

| Entry point             | Who can reach it                     | Authn/authz                                      | Note                                                                                                    |
| ----------------------- | ------------------------------------ | ------------------------------------------------ | ------------------------------------------------------------------------------------------------------- |
| The three tools, `/mcp` | Claude, for a person who approved it | `/mcp`'s token and invite check, before any tool | 60 calls a minute per person. They only read, and return public station data, nothing about the person  |
| Outbound: snow stations | The API                              | None sent                                        | The site's own clients for SNOTEL, British Columbia and Alberta. No new host, credential or stored data |

## Mitigations in place

- **Input is small and checked.** At most 10 places a call. Coordinates out of range and distances over 50 miles are refused before any outside call. A name is only repeated in the answer, cut to 100 characters, and is never logged.
- **The sources' caches and daily caps hold.** The tools call the services the site calls, so a station already read in the last hour costs nothing.
- **One slow or broken source can't hold or stop the API.** `get_snowpack` answers within 25 seconds, and a panic in one of its lookups becomes that place's failure.
- **A source's own error text goes only to the log.** Claude gets one of a few fixed sentences.
- **Station names are outside text** from government sources. They are returned as plain data fields, and none of these tools can write or change anything.

## Open risks

- [R-MEDI-833](risks/R-MEDI-833.md): Claude can ask the snow sources for more in a minute than the site can.
