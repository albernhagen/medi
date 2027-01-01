# Connecting Claude to Medi

Someone invited to Medi can add `https://medi.andybernhagen.com/mcp` to Claude as a connector, sign in and press Allow. Claude then asks Medi's API over MCP, the protocol Claude uses for other products' tools. The API has its own sign-in for that (MEDI-830, [ADR-0333](../architecture/adr/0333-mcp-sign-in-for-claude.md)), and the web server passes Claude's calls on to it and shows the page to approve them (MEDI-831, [ADR-0343](../architecture/adr/0343-connect-claude-through-the-web-server.md)). Security: [mcp-sign-in.md](../security/mcp-sign-in.md). To end a connection by hand: [runbook](../runbooks/end-claude-connection.md).

One in, one out: nothing goes. The new routes and the `mcpGrants` collection replace nothing, because Medi had no way in for another product. Nothing goes for the two pages and the footer link either: Andy chose a page of its own, linked in the footer (MEDI-831).

## Product

### The two pages

- **Connect Claude** (`/connect-claude`), linked in the footer of every signed-in page: the address to copy, the steps in Claude, and how to stop.
- **Connect Claude to Medi** (`/connect`), where Claude sends the person. It shows their account, the client's name and the host the answer goes to, then what Claude will and won't be able to do. **Allow** goes back to Claude with a code. **Cancel** goes back saying the person refused.
  - Signed out, the person signs in first and comes back with the whole request, up to about 2,000 characters.
  - When the answer goes to `localhost` or `127.0.0.1`, an app on this computer, it says so and to press Cancel unless the person just started it there.
  - The list of what Claude can do is Andy's (MEDI-831): read what the person sees in Medi, and add a saved area. The owner's also has the state of the daily jobs and caps, and Medi's production logs. Claude can't read the invite list for anyone; only the owner is told that there is one.
  - A request the API refuses shows "This request to connect isn't one Medi can use", with no buttons. When Medi can't check it, the page says so and has a "Try again" link.

To check it on a phone and a computer: open `/connect-claude` and follow its steps.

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

| Answer                                                                                   | When                                                                                                                                                                                                                           |
| ---------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 400 `invalid_request`, `invalid_client`, `invalid_target` or `unsupported_response_type` | The authorization request is wrong. The page shows it; nothing is redirected                                                                                                                                                   |
| 400 `invalid_grant`                                                                      | The code was used, is over 60 seconds old or doesn't match the request, the refresh token is dead, or the person was taken off the invite list. Claude asks to connect again                                                   |
| 400 `invalid_request` from `/mcp`                                                        | The body is a JSON-RPC batch, which would count as one call toward the limit                                                                                                                                                   |
| 401 with `WWW-Authenticate: Bearer resource_metadata="…"`                                | `/mcp` got no token, an expired one, or one that isn't an MCP access token                                                                                                                                                     |
| 403 `not_invited`                                                                        | The person was taken off the invite list                                                                                                                                                                                       |
| 429 `rate_limited`                                                                       | Over 60 calls to `/mcp` in a minute by one person, or with one token. They don't count toward the site's 140                                                                                                                   |
| 503 `temporarily_unavailable`                                                            | Firestore, the invite list or Claude's document can't be read, or a cap was reached: 120 token lookups (60 for one token on `/oauth/token`) or 30 document fetches a minute, or 30 new codes and tokens an hour for one person |

The web server passes `/mcp`, `/oauth/token` and the three `/.well-known/` addresses on with their answers unchanged. It adds three of its own, as OAuth 2 errors:

| Answer                 | When                                                                                                                                                                         |
| ---------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 413 `invalid_request`  | The body is over 1 MB                                                                                                                                                        |
| 429 with `Retry-After` | On `/mcp` and `/oauth/token`: 30 calls from one address got a 400 or 401 within a minute, or 60 are waiting for an answer at once. Calls that work are not counted in the 30 |
| 502                    | The API can't be reached, took over 60 seconds, or Cloud Run refused the web server. Never a 401, which would make Claude ask the person to sign in again                    |

### Tools

- `whoami` returns the signed-in `email`, and `owner`, true for the account that manages the invite list.
- `read_logs` ([claude-log-tools.md](claude-log-tools.md)) and `get_admin_status` ([claude-area-tools.md](claude-area-tools.md)) are for Medi's owner alone. For anyone else they are not in the list, and a call gets the protocol's own error for a tool that doesn't exist.
- Every other group of tools has its own page, `docs/features/claude-<group>-tools.md`.

## Architecture

- `apps/api/internal/mcpauth` holds the rules and three ports: `Store` for grants (what a code or token stands for), `Documents` for a client's metadata document and `InviteChecker` for the invite list. `clients.go` has the rules for clients and redirect addresses.
- `internal/mcpauth/firestoregrants` keeps grants in `mcpGrants` ([data.md](../architecture/data.md)). `internal/mcpauth/clientdocs` fetches the documents. `internal/mcpauth/mcpauthtest` has the fake store and the contract both stores pass.
- `cmd/api/mcp.go` sets it up, checks tokens on `/mcp` and builds the MCP server on the official Go SDK. `cmd/api/oauth.go` has the OAuth handlers.
- **Web pass-through:** `apps/web/lib/api-pass-through.ts` sends a call on, adds the web server's identity token and keeps to the lists of headers; `api-pass-through-limit.ts` counts the failed ones. Each address has a route handler of one line (`app/mcp`, `app/oauth/token`, `app/.well-known`). `API_PATHS` in `app/sign-in/session.ts` is the list `proxy.ts` leaves alone: no session read or renewed, no cookie passed on.
- **Consent page:** `apps/web/app/connect`. `page.tsx` asks `GET /oauth/request` and `GET /me`, `actions.ts` is Allow, `connect.ts` has the rules, and `lib/oauth-client.ts` calls the API. The page's form may end at Claude's hosts, which the content security policy allows here only.
- **To add tools,** make `cmd/api/mcptools_<group>.go` with an `init` that calls `addMCPTools`, as `mcptools_account.go` does. No shared file changes. A tool for Medi's owner only uses `addOwnerMCPTools` instead: it is then on a second server, which only the owner's calls reach ([ADR-0376](../architecture/adr/0376-claude-can-add-an-area-and-owner-tools-have-their-own-server.md)). Mark a tool that only reads with `ReadOnlyHint`; `oauth_test.go` names the one that doesn't. In a tool, `auth.UserFrom(ctx)` is the signed-in user, as in any handler. A panic in a tool fails that call and is logged; the API keeps running.
- Tests: `cmd/api/oauth_test.go` runs the SDK's own client through the whole sign-in, `whoami` and a refresh. `cmd/api/mcp_test.go` has the token, invite and limit checks, `internal/mcpauth/mcpauth_test.go` the rules. On the web: `lib/api-pass-through.test.ts`, `lib/api-pass-through-limit.test.ts`, `lib/oauth-client.test.ts`, `app/connect/page.test.tsx`, `proxy.test.ts`, and `e2e/connect.spec.ts` in a real browser ([browser-tests.md](browser-tests.md)).
