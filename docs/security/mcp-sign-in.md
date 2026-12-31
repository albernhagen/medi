# Security: Claude's sign-in and the MCP endpoint

Covers the OAuth 2 server that gives Claude tokens, and `/mcp`, the endpoint they open (`apps/api/internal/mcpauth`, `apps/api/cmd/api/mcp.go`, `oauth.go`; MEDI-830, [ADR-0333](../architecture/adr/0333-mcp-sign-in-for-claude.md)). How it works: [mcp-connection.md](../features/mcp-connection.md).

## Entry points

In prod the API is private and only the web server can call it, so none of these can be reached from outside until the web server passes them on (the next ticket). The last column assumes it does.

| Entry point                                                                                                  | Who can reach it                      | Authn/authz                                                     | Note                                                                                         |
| ------------------------------------------------------------------------------------------------------------ | ------------------------------------- | --------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| `GET /.well-known/oauth-protected-resource` (and with `/mcp`), `GET /.well-known/oauth-authorization-server` | Anyone                                | None                                                            | Fixed text from the site's address. No input, no data                                        |
| `POST /oauth/token`                                                                                          | Anyone                                | A code with its PKCE verifier, or a refresh token               | Body up to 16 KB, form-encoded, each parameter once                                          |
| `GET /oauth/request`, `POST /oauth/approve`                                                                  | Invited, signed-in users              | Firebase ID token (`requireSignIn`), and the 140-a-minute limit | The user comes only from the token. Every check runs again on approve                        |
| `POST /mcp` (`GET` and `DELETE` answer 405)                                                                  | Claude, for a person who approved it  | An MCP access token, and the invite list on each call           | Body up to 64 KB, one call in each, 60 calls a minute per person                             |
| Outbound: a client's document on `claude.ai` or `claude.com`                                                 | The API, when a signed-in person asks | None sent                                                       | 5-second timeout, 16 KB, no redirects, at most 30 a minute; kept an hour, a failure a minute |

## Credentials

Made by the API with `crypto/rand`, 256 bits each. Only their SHA-256 is stored, in Firestore's `mcpGrants`.

| Credential    | Lasts               | What it does                                                              |
| ------------- | ------------------- | ------------------------------------------------------------------------- |
| Code          | 60 seconds, one use | With the PKCE verifier only Claude has, gives the first two tokens        |
| Access token  | 1 hour              | Opens `/mcp` as one person                                                |
| Refresh token | 30 days             | Gives access tokens. In its last 7 days it also gives a new refresh token |

## Mitigations in place

- **The two kinds of token don't mix.** A Firebase token has dots and is refused on `/mcp` before anything is looked up. An MCP token is refused on every other route; a test walks them all.
- **A kind is part of the stored ID**, so a refresh token or code never works as an access token, or the other way round.
- **A code works once.** Reading and deleting it is one transaction. It is taken before the verifier, client and redirect address are checked, so a wrong guess uses it up.
- **PKCE is required, S256 only**, so a stolen code is no use without the verifier.
- **The API can't be made to call another host.** The client ID must be a plain https address on `claude.ai` or `claude.com`: no port, user name, query or dot segments.
- **A code can't be sent elsewhere.** The redirect address must be one the client's document lists, character for character. Only the port may differ, and only for `http://localhost` and `http://127.0.0.1`. A refusal is shown on the page and never redirected.
- **The redirect names the issuer** (`iss`), so Claude can tell Medi's answer from another server's.
- **The client's name is outside text.** The API cuts it to one line of 100 printable characters; the consent page must still show it as text only.
- **Removing an invite ends access** within 60 seconds. `/mcp` refuses the call, and `POST /oauth/token` makes no token and deletes the refresh token it was sent. An unreadable invite list lets nobody in and deletes nothing.
- **Nothing secret in logs or errors.** A test runs each step and each failure and searches the log for the code, both tokens, the email and the user ID. The Firestore client's errors never hold a document's address.
- **Answers with a token are `no-store`**, and a code or token in the address of `POST /oauth/token` is ignored, because addresses end up in request logs.
- **Caps:** 120 grant lookups a minute per process, whoever asks. Text that can't be a token is refused without one. One process makes at most 30 codes and tokens an hour for one person, so a stolen refresh token can't fill Firestore. A batch (many calls in one body) is refused, so it can't get around the 60 calls a minute.

## Open risks

- [R-MEDI-830](risks/R-MEDI-830.md): a stolen refresh token keeps working, and Medi has no way to end one connection.
- [R-MEDI-830-2](risks/R-MEDI-830-2.md): one caller can use up the lookups and stop Claude for everyone.
