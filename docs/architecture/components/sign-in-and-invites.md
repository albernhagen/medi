# Sign-in and invites

Who gets in, and the checks in front of every API route.

## Sign-in

Sign-in is a trust boundary ([ADR-0059](../adr/0059-sign-in-session-and-get-me.md), [feature](../../features/sign-in.md)): `/sign-in` signs a test Google account in on the Auth emulator from the Next.js server, keeps the Firebase ID token in an HttpOnly cookie, and passes it to the API's `GET /me`. That route (`internal/auth`, with Google's signing keys from the `internal/auth/googlekeys` adapter) checks the token and the invite list, and answers 401 or 403 when it fails.

On the deployed site the same server runs Google's OAuth code flow instead: `/sign-in/google` sends the browser to Google with state, nonce and PKCE, and `/sign-in/callback` trades the code for Google's ID token and that for a Firebase ID token through Firebase Auth's `accounts:signInWithIdp`, with no Firebase code in the browser ([ADR-0095](../adr/0095-google-sign-in-by-server-side-code-flow.md)).

`GET /me` also says which units the account reads Medi in, inches or metric, and `PUT /me/units` saves the choice as the field `units` on `users/{uid}`. `internal/units` holds the rule and `internal/units/firestoreunits` the storage. When the units can't be worked out within 2 seconds, `GET /me` answers with inches, so sign-in never depends on them ([ADR-0385](../adr/0385-unit-choice-on-the-users-document.md), [feature](../../features/unit-choice.md)).

## Checks on every API route

The same check, one middleware, sits in front of every API route but `GET /health`, `GET /ping` and the ones that connect Claude (below), and puts the user in the request context; `/forecast` sends the cookie's token on every API call and sends a signed-out visitor to `/sign-in` and back ([ADR-0062](../adr/0062-every-api-route-needs-sign-in.md), [feature](../../features/signed-in-api.md)).

After it, a second middleware allows each user 140 requests a minute, counted in each instance's memory: each instance allows the limit divided by `MEDI_RATELIMIT_MAXINSTANCES` (1 by default), so the limit holds across instances with no shared storage ([ADR-0093](../adr/0093-per-user-rate-limit-in-memory.md), [ADR-0140](../adr/0140-per-user-rate-limit-across-instances.md), [ADR-0172](../adr/0172-per-user-rate-limit-sized-from-page-requests.md), [feature](../../features/rate-limit.md)).

In prod, with `MEDI_API_AUDIENCE` set, the web server adds a second token to each call: its own Google identity token in `X-Serverless-Authorization`, which lets it through to the private API ([ADR-0086](../adr/0086-web-sends-a-google-identity-token-to-the-private-api.md)).

## Claude's connection

Claude signs in to the API's MCP endpoint, `/mcp`, with OAuth 2 tokens the API gives out itself: the `internal/mcpauth` domain package holds the rules, `internal/mcpauth/firestoregrants` keeps each token's hash in Firestore, and `internal/mcpauth/clientdocs` fetches the document that says who the client is, from `claude.ai` or `claude.com` only. These tokens open `/mcp` and nothing else, a Firebase token doesn't open it, and the invite list below is asked on every call ([ADR-0333](../adr/0333-mcp-sign-in-for-claude.md), [feature](../../features/mcp-connection.md)). The web portal passes `/mcp`, `/oauth/token` and the discovery addresses on, and its `/connect` page is where a signed-in person allows the connection ([ADR-0343](../adr/0343-connect-claude-through-the-web-server.md)).

## Invite list

The invite list is the Firestore collection `invites`, read through the `InviteList` port by the `internal/auth/firestoreinvites` adapter over Google's Go Firestore client ([ADR-0168](../adr/0168-invite-list-over-googles-go-firestore-client.md)); the API remembers a yes for 60 seconds and a no for 5, and answers 503 when Firestore can't be read.

The owner, the account `MEDI_OWNEREMAIL` names, lists, adds and removes invites on the web portal's `/admin` page through `GET /invites`, `POST /invites`, `POST /invites/welcome` and `POST /invites/remove`; the `internal/invites` domain package does it, and sends each new person a welcome email through the digest's Resend adapter and daily cap ([ADR-0149](../adr/0149-the-owner-manages-invites-on-the-site.md)). The `apps/api/cmd/invite` command does the same for local development, without the email, and `firestore.rules` deny every client ([ADR-0066](../adr/0066-invite-list-in-firestore.md), [feature](../../features/invites.md)).

On the same page the owner turns CAIC's full Regional Discussion on or off for a person, through `POST /invites/caic-discussion`. The choice is a field of their `invites` document. `internal/invites` puts it together with the `MEDI_CAIC_OWNEREMAIL` setting, holds the limit of 3 readers, and answers `GET /avalanche/discussion` when it asks who may read the text ([ADR-0239](../adr/0239-the-owner-picks-caic-readers-on-the-admin-page.md)).
