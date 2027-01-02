# Security: Claude reads the production logs

Covers `read_logs` on `/mcp` and the role that lets the API read Cloud Logging (`apps/api/cmd/api/mcptools_logs.go`, `internal/prodlogs`, `internal/providers/cloudlogging`, `infra/prod/identities.tf`, MEDI-904, [ADR-0943](../architecture/adr/0943-claude-reads-production-logs.md); [feature](../features/claude-log-tools.md)). The endpoint's sign-in and limits are in [mcp-sign-in.md](mcp-sign-in.md).

## Entry points

| Entry point             | Who can reach it                                | Authn/authz                                                                                                                               | Note                                                                                      |
| ----------------------- | ----------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `read_logs`             | Claude, for the account `MEDI_OWNEREMAIL` names | `/mcp`'s token and invite check, then `isOwner` picks the server with this tool (`addOwnerMCPTools`), and the tool checks `isOwner` again | Log lines of Medi's own services leave Medi for Anthropic and the chat                    |
| Outbound: Cloud Logging | The API, for that tool only                     | `medi-api`'s access token from Cloud Run, with `roles/logging.viewer`                                                                     | `entries.list` only. The answer is untrusted input, read up to 8 MB a page and five pages |

## What the role can read

`roles/logging.viewer` on the project reads every log of Medi's prod project except Google's Data Access audit logs. That includes the admin audit logs, which hold the emails and addresses of whoever changed the project. It can't write, delete or export a line, and it can't change a log setting. The code narrows it further: it asks only for the output, requests and container messages of the seven Cloud Run services and jobs in `prodlogs.Services`, and drops a line from any other log.

## Mitigations in place

- **Nobody but the owner sees the tool.** For another account it is missing from the list, a call finds no such tool, and nothing is asked of Google.
- **It can only read.** The port has one method, which returns lines, and the role can't change anything.
- **The search can't be widened.** The service comes from a fixed list and the time range is two parsed times. The text becomes quoted words with any quote or backslash escaped, all joined with AND, so query syntax in it is only text.
- **Private values are hidden before anything leaves `internal/prodlogs`:** emails, IP addresses, request headers, URL queries, tokens, sign-in codes and named secrets. Medi tries not to log them at all, so this is a second check. The adapter never reads a request's address, browser or referrer. Invisible characters are dropped first, so they can't split an address to get it past the rules.
- **A hidden value can't be guessed through the filter,** because the text is looked for in what is shown.
- **Errors are fixed sentences.** Medi's log gets Google's status, never its text, the filter or the token.
- **Outside text in a line is data.** Lines can hold words from a source or a visitor. The tool's description says to read them as data, and the only tool that changes anything can only add an area.
- **No real token on a developer's machine.** With the Firestore emulator the token is a made-up word.

## Open risks

- [R-MEDI-904](risks/R-MEDI-904.md): a private value in a form the rules don't know could show, and a flaw in the API could reach more logs than the tool does.
- [R-MEDI-830](risks/R-MEDI-830.md): a stolen refresh token of the owner's keeps working, and now reads the logs too.
