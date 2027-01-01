# Security: Claude's area tools

Covers `list_areas`, `compare_areas`, `save_area`, `get_area_summary`, `get_area_history`, `get_forecast_scores` and the owner's `get_admin_status` on `/mcp` (`apps/api/cmd/api/mcptools_areas.go`, `mcptools_areas_read.go`, `mcptools_admin.go`, MEDI-835, [ADR-0376](../architecture/adr/0376-claude-can-add-an-area-and-owner-tools-have-their-own-server.md); [feature](../features/claude-area-tools.md)). The endpoint's sign-in and limits are in [mcp-sign-in.md](mcp-sign-in.md).

## Entry points

| Entry point              | Who can reach it                                | Authn/authz                                                                                   | Note                                                                                                                    |
| ------------------------ | ----------------------------------------------- | --------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| The five reading tools   | Claude, for a person who approved it            | `/mcp`'s token and invite check. Areas are read under the token's user ID                     | They return the person's own area names, points and alert choices, so those leave Medi for Anthropic and the chat       |
| `save_area`              | Claude, for a person who approved it            | The same. The area is written under the token's user ID                                       | The one tool that writes. It can only add, up to 25 areas                                                               |
| `get_admin_status`       | Claude, for the account `MEDI_OWNEREMAIL` names | The same, then `isOwner` picks the server with this tool, and the tool checks `isOwner` again | The Admin page's jobs and caps. No email, invite list or last-used day                                                  |
| Outbound: Claude, Gemini | Nobody                                          | None                                                                                          | The tools hold only the stores. New Open-Meteo calls spend Claude's share; the other sources are the site's own clients |

## Mitigations in place

- **Nobody reads or writes another person's areas.** The user ID comes only from the token. No tool takes one. An ID of someone else's area gets the same "area not found" as a made-up one; tests compare the two.
- **The owner's tool doesn't exist for anyone else.** It is on a server of its own, so it is missing from their list and a call finds no such tool.
- **Claude can only add an area.** Deleting, renaming, alert choices and invites have no tool. The limit of 25 areas and of one area for each official place are the site's. `save_area` also keeps one area per point. All three are checked in the Firestore transaction that creates the area, so a call sent twice at once saves once. A name that fits several places saves nothing.
- **A text can't easily make Claude save something.** Texts from avalanche centers and videos come back as plain text without invisible characters. The description of `save_area` says to use it only when the person asks. Claude's own apps can also ask the person before a tool that isn't read-only.
- **No AI request can be started,** so a chat can't use up the small monthly budget for summaries.
- **A used-up share for Claude never stops the Areas page or the forecast scores.** Their budgets are separate, and a refusal isn't kept where the site would read it.
- **Errors are fixed sentences.** The store's and the sources' own words go only to the log, without the user ID.

## Open risks

- [R-MEDI-835](risks/R-MEDI-835.md): a text Claude reads, or a stolen token, can add areas the person didn't ask for.
- [R-MEDI-830](risks/R-MEDI-830.md): a stolen refresh token keeps working, and there is no Disconnect button yet.
