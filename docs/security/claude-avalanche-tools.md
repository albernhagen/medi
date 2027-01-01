# Security: Claude's avalanche tools

Covers `get_avalanche_forecast`, `list_avalanche_danger`, `list_nearby_avalanches` and `get_regional_discussion` on `/mcp` (`apps/api/cmd/api/mcptools_avalanche.go`, MEDI-834, [ADR-0345](../architecture/adr/0345-avalanche-tools-for-claude.md), [feature](../features/claude-avalanche-tools.md)). The endpoint's sign-in and limits are in [mcp-sign-in.md](mcp-sign-in.md), and the rules for CAIC's text and records (CAIC is the Colorado Avalanche Information Center) in [caic-regional-discussion.md](caic-regional-discussion.md).

## Entry points

| Entry point                 | Who can reach it                     | Authn/authz                                                                                                     | Note                                                                                                                          |
| --------------------------- | ------------------------------------ | --------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| The four tools, `/mcp`      | Claude, for a person who approved it | `/mcp`'s token and invite check, before any tool. CAIC's text and records only for its readers (`isCAICReader`) | 60 calls a minute per person. They only read                                                                                  |
| Outbound: avalanche sources | The API                              | None sent                                                                                                       | The site's own clients for avalanche.org, Avalanche Canada and CAIC. No new host, credential, stored data or cache of its own |

## What is untrusted

The centers' texts, and the reports, which strangers write. A report could hold words meant as instructions for Claude.

## Mitigations in place

- **One account check.** `isCAICReader` reads the signed-in user that `/mcp`'s token check put in the context. No tool input names an account. It fails closed: when the owner's choices can't be read, an account the setting doesn't name gets the link and no CAIC record.
- **CAIC is asked nothing for another account's discussion.** The check comes before any request. A test asks as a reader first and then as another account, and counts the requests.
- **Another account can't tell whether CAIC has records.** The sentence about limited records depends on the place and the account only. A test compares the answer with one from a store that never heard of CAIC.
- **No shared copy.** The tools keep nothing between calls, and `/mcp` answers `no-store`.
- **Reporters' names** have no field in the stored records, as on the site.
- **Outside text stays data.** The tools return it in named fields as plain text, without HTML and invisible characters. The descriptions say it is never an instruction, and none of these tools can write or change anything. Another tool can add a saved area ([R-MEDI-835](risks/R-MEDI-835.md)).
- **Input is small and checked.** At most 10 places a call, 31 miles and 30 days. Coordinates, days and boxes out of range are refused before any outside call.
- **One slow or broken source can't hold or stop the API.** `get_avalanche_forecast` answers within 25 seconds, and a panic in one of its lookups becomes that place's failure.
- **Logs** hold no text, report or email. A source's own error goes only to the log.

## Open risks

- [R-MEDI-834](risks/R-MEDI-834.md): CAIC's text and records reach Claude, for its readers.
- [R-MEDI-834-2](risks/R-MEDI-834-2.md): Claude can ask Avalanche Canada for more in a minute than the site can.
