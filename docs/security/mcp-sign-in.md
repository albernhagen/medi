# Security: Claude's sign-in and the MCP endpoint

Covers the OAuth 2 server that gives Claude tokens, and `/mcp`, the endpoint they open (`apps/api/internal/mcpauth`, `apps/api/cmd/api/mcp.go`, `oauth.go`; MEDI-830, [ADR-0333](../architecture/adr/0333-mcp-sign-in-for-claude.md)), and the web server's part: the addresses it passes on and the consent page (`apps/web/lib/api-pass-through.ts`, `apps/web/app/connect`; MEDI-831, [ADR-0343](../architecture/adr/0343-connect-claude-through-the-web-server.md)). How it works: [mcp-connection.md](../features/mcp-connection.md).

## Entry points

In prod the API is private and only the web server can call it. The web server passes on the first two rows and `/mcp`, and nothing else. It calls `/oauth/request` and `/oauth/approve` itself, for the consent page.

| Entry point                                                                                                  | Who can reach it                      | Authn/authz                                                     | Note                                                                                         |
| ------------------------------------------------------------------------------------------------------------ | ------------------------------------- | --------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| `GET /.well-known/oauth-protected-resource` (and with `/mcp`), `GET /.well-known/oauth-authorization-server` | Anyone                                | None                                                            | Fixed text from the site's address. No input, no data                                        |
| `POST /oauth/token`                                                                                          | Anyone                                | A code with its PKCE verifier, or a refresh token               | Body up to 16 KB, form-encoded, each parameter once                                          |
| `GET /oauth/request`, `POST /oauth/approve`                                                                  | Invited, signed-in users              | Firebase ID token (`requireSignIn`), and the 140-a-minute limit | The user comes only from the token. Every check runs again on approve                        |
| `POST /mcp` (`GET` and `DELETE` answer 405)                                                                  | Claude, for a person who approved it  | An MCP access token, and the invite list on each call           | Body up to 64 KB, one call in each, 60 calls a minute per person                             |
| Outbound: a client's document on `claude.ai` or `claude.com`                                                 | The API, when a signed-in person asks | None sent                                                       | 5-second timeout, 16 KB, no redirects, at most 30 a minute; kept an hour, a failure a minute |

The web server's own:

| Entry point                           | Who can reach it         | Authn/authz                                                              | Note                                                                                                      |
| ------------------------------------- | ------------------------ | ------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------- |
| The five addresses it passes on       | Anyone                   | The API's own, above                                                     | Body up to 1 MB, 60-second timeout; 30 failed calls a minute from one address                             |
| `GET /connect?…` and its Allow button | Invited, signed-in users | The session cookie, checked by the API; Next.js checks the Origin header | The query is outside text. Nothing of it is shown, and no button, until the API says the request is valid |
| `GET /connect-claude`                 | Signed-in users          | The session cookie must be there                                         | Fixed text and the site's own address                                                                     |

## Credentials

Made by the API with `crypto/rand`, 256 bits each. Only their SHA-256 is stored, in Firestore's `mcpGrants`. A TTL policy (`infra/prod/firestore.tf`) has Firestore delete each document after its `expiresAt`, usually within a day. The API refuses an expired one whether or not it is gone.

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
- **A code can't be sent elsewhere.** The redirect address must be one the client's document lists, character for character. Only the port may differ, and only for `http://localhost` and `http://127.0.0.1`. An empty port (`localhost:`) is refused, so the consent page's warning about this computer can't be dodged that way. A refusal is shown on the page and never redirected.
- **The redirect names the issuer** (`iss`), so Claude can tell Medi's answer from another server's.
- **The client's name is outside text.** The API cuts it to one line of 100 printable characters; the consent page must still show it as text only.
- **One tool can write, and only the owner gets the owner's tools.** `save_area` adds a saved area to the token's own account ([claude-area-tools.md](claude-area-tools.md)). Every other tool is marked read-only, and a test fails for a new one that isn't. Tools for Medi's owner are on a server of their own, which `/mcp` picks for each call by the account.
- **Removing an invite ends access** within 60 seconds. `/mcp` refuses the call, and `POST /oauth/token` makes no token and deletes the refresh token it was sent. An unreadable invite list lets nobody in and deletes nothing.
- **Nothing secret in logs or errors.** A test runs each step and each failure and searches the log for the code, both tokens, the email and the user ID. The Firestore client's errors never hold a document's address.
- **Answers with a token are `no-store`**, and a code or token in the address of `POST /oauth/token` is ignored, because addresses end up in request logs.
- **Caps:** 120 grant lookups a minute per process, whoever asks, of which one token gets at most 60, whether it is sent as an access token, a refresh token or a code. A token over its 60 is refused before the lookup (429 on `/mcp`, 503 on `/oauth/token`). Text that can't be a token is refused without one. One process makes at most 30 codes and tokens an hour for one person, so a stolen refresh token can't fill Firestore. A batch (many calls in one body) is refused, so it can't get around the 60 calls a minute.

In the web server:

- **No cookie goes to the API or comes back.** `proxy.ts` takes the cookies off these five addresses first, and only a short list of headers is passed on. Tests check both.
- **Only those five.** Each address is an exact match with a fixed API path. The caller's query is dropped, so a code put there by mistake goes no further.
- **Made-up tokens are limited by address:** after 30 answers of 400 or 401 in a minute, 429. The address is the one Google's front end adds to `X-Forwarded-For`, which the caller can't set.
- **An outage doesn't sign Claude out.** When the API can't be reached, or Cloud Run refuses the web server, the answer is 502.
- **A person can't be tricked into pressing Allow on another site:** the page can't be framed, and Next.js refuses an action sent from another origin. The page names the account, the client and the host the answer goes to, and warns when that is an app on this computer.
- **No open redirect.** Allow goes only to the address the API returns, and Cancel only to one it has just checked. A refused request shows a message.
- **What the page says Claude can do** never mentions the invite list or Medi's daily jobs to anyone but the owner.
- **Medi's own logs never hold** the query of `/connect`, the body of `/oauth/token`, or the address with the code. Cloud Run's request log does hold the address of each page opened, with the client's state and PKCE challenge in it, as it does for every page. Neither is of use without the code, which goes to Claude and never to an address of Medi's.

## Open risks

- [R-MEDI-830](risks/R-MEDI-830.md): a stolen refresh token keeps working, and Medi has no way to end one connection.
- [R-MEDI-830-2](risks/R-MEDI-830-2.md): callers from several addresses, or with several valid tokens, can use up the lookups and stop Claude for everyone for a while.
