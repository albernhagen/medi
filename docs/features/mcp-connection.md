# Connecting Claude to Medi

Claude can sign in to Medi's API and ask it who is signed in, over MCP, the protocol Claude uses for other products' tools (MEDI-830, [ADR-0333](../architecture/adr/0333-mcp-sign-in-for-claude.md)). It isn't reachable yet: the consent page (`/connect`) and the web server's pass-through come in the next ticket. Security: [mcp-sign-in.md](../security/mcp-sign-in.md). To end a connection by hand: [runbook](../runbooks/end-claude-connection.md).

One in, one out: nothing goes. The new routes and the `mcpGrants` collection replace nothing, because Medi had no way in for another product.

## Product

### How a connection is made

1. Claude calls `POST /mcp` without a token. The 401 answer names the address that describes the sign-in.
2. Claude reads that, then sends the person's browser to `/connect` on the site.
3. The page asks `GET /oauth/request` what to show, and on approval `POST /oauth/approve` for the address to go back to, which holds a code.
4. Claude trades the code at `POST /oauth/token` for an access token (an hour) and a refresh token (30 days), and gets new access tokens with the second.

A refresh in the last 7 days of the 30 also gives a new refresh token. So someone who uses the connection at least once a week stays connected; someone who misses that week connects again.

### Routes

None of them exist unless `MEDI_PUBLIC_URL` is the site's https address (`http://localhost` works on a developer machine).

| Route                                         | Sign-in           | What it does                                                                                                         |
| --------------------------------------------- | ----------------- | -------------------------------------------------------------------------------------------------------------------- |
| `GET /.well-known/oauth-protected-resource`   | none              | Says what the tokens are for. Also at the same path with `/mcp` after it                                             |
| `GET /.well-known/oauth-authorization-server` | none              | Says where to approve and get tokens, and what is supported                                                          |
| `GET /oauth/request`                          | Firebase ID token | Takes the authorization request as its query. Returns `clientName` and `redirectHost`                                |
| `POST /oauth/approve`                         | Firebase ID token | Takes the same parameters as JSON, under their OAuth names. Checks them again and returns `redirectTo`               |
| `POST /oauth/token`                           | none              | Form-encoded, the `authorization_code` and `refresh_token` grants. A code or refresh token is the proof              |
| `POST /mcp`                                   | MCP access token  | The MCP endpoint. `GET` and `DELETE` answer 405, as MCP asks of a server that starts no messages and has no sessions |

| Answer                                                                                   | When                                                                                                                                                                                      |
| ---------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 400 `invalid_request`, `invalid_client`, `invalid_target` or `unsupported_response_type` | The authorization request is wrong. The page shows it; nothing is redirected                                                                                                              |
| 400 `invalid_grant`                                                                      | The code was used, is over 60 seconds old or doesn't match the request, the refresh token is dead, or the person was taken off the invite list. Claude asks to connect again              |
| 400 `invalid_request` from `/mcp`                                                        | The body is a JSON-RPC batch, which would count as one call toward the limit                                                                                                              |
| 401 with `WWW-Authenticate: Bearer resource_metadata="…"`                                | `/mcp` got no token, an expired one, or one that isn't an MCP access token                                                                                                                |
| 403 `not_invited`                                                                        | The person was taken off the invite list                                                                                                                                                  |
| 429 `rate_limited`                                                                       | Over 60 calls to `/mcp` in a minute by one person. They don't count toward the site's 140                                                                                                 |
| 503 `temporarily_unavailable`                                                            | Firestore, the invite list or Claude's document can't be read, or a cap was reached: 120 token lookups or 30 document fetches a minute, or 30 new codes and tokens an hour for one person |

### Tools

- `whoami` returns the signed-in `email`, and `owner`, true for the account that manages the invite list.
- Every other group of tools has its own page, `docs/features/claude-<group>-tools.md`.

## Architecture

- `apps/api/internal/mcpauth` holds the rules and three ports: `Store` for grants (what a code or token stands for), `Documents` for a client's metadata document and `InviteChecker` for the invite list. `clients.go` has the rules for clients and redirect addresses.
- `internal/mcpauth/firestoregrants` keeps grants in `mcpGrants` ([data.md](../architecture/data.md)). `internal/mcpauth/clientdocs` fetches the documents. `internal/mcpauth/mcpauthtest` has the fake store and the contract both stores pass.
- `cmd/api/mcp.go` sets it up, checks tokens on `/mcp` and builds the MCP server on the official Go SDK. `cmd/api/oauth.go` has the OAuth handlers.
- **To add tools,** make `cmd/api/mcptools_<group>.go` with an `init` that calls `addMCPTools`, as `mcptools_account.go` does. No shared file changes. In a tool, `auth.UserFrom(ctx)` is the signed-in user, as in any handler. A panic in a tool fails that call and is logged; the API keeps running.
- Tests: `cmd/api/oauth_test.go` runs the SDK's own client through the whole sign-in, `whoami` and a refresh. `cmd/api/mcp_test.go` has the token, invite and limit checks, `internal/mcpauth/mcpauth_test.go` the rules.
