# Security: Claude's log tool

Covers `read_logs` on `/mcp` (`apps/api/cmd/api/mcptools_logs.go`, `internal/prodlogs`, `internal/providers/cloudlogging`; MEDI-904, [ADR-0386](../architecture/adr/0386-claude-reads-production-logs.md), [feature](../features/claude-log-tools.md)) and the role that lets the API read the logs. The endpoint's sign-in and limits are in [mcp-sign-in.md](mcp-sign-in.md).

## Entry points

| Entry point                                             | Who can reach it                                | Authn/authz                                                                                                          | Note                                                                                                                            |
| ------------------------------------------------------- | ----------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `read_logs`, on `/mcp`                                  | Claude, for the account `MEDI_OWNEREMAIL` names | `/mcp`'s token and invite check, then `isOwner` picks the server with this tool, and the tool checks `isOwner` again | Reads only. 60 calls a minute, one search at a time                                                                             |
| Outbound: `POST logging.googleapis.com/v2/entries:list` | The API                                         | The access token of `medi-api`, from Cloud Run's metadata server                                                     | At most 10 a search, 15 seconds and 16 MB each, no redirects. Free. Google allows 60 a minute for the project, and then refuses |

## Credentials

`medi-api` has `roles/logging.viewer` on the prod project (`infra/prod/identities.tf`). No key is made.

- **What the role can read:** every log of the project, of every service and job, with callers' IP addresses and browsers. Also the admin activity audit logs, which name who changed what in the project. Not the data access audit logs.
- **What it can't do:** write, delete or export a log, or change a log setting.
- `medi-deploy` and code merged to `main` can run as `medi-api`, so they can use the role too (R-MEDI-DEPLOY in [prod-infra.md](prod-infra.md)).

## Mitigations in place

- **The tool doesn't exist for anyone but the owner.** It is on the owner's server ([ADR-0376](../architecture/adr/0376-claude-can-add-an-area-and-owner-tools-have-their-own-server.md)), so it is missing from everyone else's list, a call finds no such tool, and nothing is asked of Google. Tests check all three.
- **The consent page says so.** It tells the owner that Claude can read the production logs. A connection the owner approved before the tool existed can use it too, without a new approval.
- **The code can't do more than read.** The port has one method and the client one address.
- **Only Medi's services and jobs.** The name must be in a fixed list. The query names the service and Cloud Run's four logs, so audit logs are never asked for.
- **No text from the caller reaches the query.** The text filter is compared in the API, after private parts are taken out, so it can't widen the search or confirm a hidden value.
- **Little comes back.** The API asks Google for the time, severity, text and, for a request, its method, address, status and duration. Callers' IP addresses, browsers and other fields of the request log are never sent to it.
- **Private parts are replaced** before a line is shown: email and IP addresses, URL queries, request headers, tokens, keys, codes, coordinates and long random text. Medi's own lines often hold the coordinates someone looked up or saved. Invisible characters are removed first, so that they can't split an address.
- **Google's error text is dropped.** Claude gets a fixed sentence, and the API's log only the status.
- **No real credential in the made-up-data stack.** The API sends the word `made-up`, and the stand-in refuses any other token.

## Open risks

- [R-MEDI-904](risks/R-MEDI-904.md): private text that no pattern knows can reach the owner's chat.
- [R-MEDI-904-2](risks/R-MEDI-904-2.md): anyone can put text in a request's path, and Claude reads it.
