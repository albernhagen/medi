---
title: The API gives Claude its own tokens, which open only the MCP endpoint
status: proposed
date: 2026-12-31
---

# ADR-0333: The API gives Claude its own tokens, which open only the MCP endpoint

Adds to [ADR-0062](0062-every-api-route-needs-sign-in.md) (every API route needs sign-in): its list of open routes gets four more, and `/mcp` has a sign-in check of its own.

## Context

MCP is the protocol Claude uses to call another product's tools. Claude's connectors sign in with OAuth 2: they find the sign-in from a 401 answer, send the person's browser to approve, and get a token. The API knew only Firebase ID tokens, which last an hour and are made for Medi's own web portal, so Claude can't get one (MEDI-830). andy-intelligence already has a server for the same client in TypeScript (its ADR-0039), and this follows the same design in Go.

## Decision

- **A small OAuth 2 server in the API**, in `internal/mcpauth`. The person signs in to Medi as they do today and approves; the API gives Claude a code, then an access token.
- **Two kinds of token that don't mix.** An MCP token opens only `/mcp`. A Firebase token opens every signed-in route but `/mcp`. A leaked MCP token can't read or change anything else.
- **Random tokens, stored as hashes.** Each is 256 random bits. Firestore holds its SHA-256 with the user ID, email, client and expiry, so a copy of the database signs nobody in.
- **Only Claude.** The client ID is the address of a JSON document on `claude.ai` or `claude.com`, which lists where codes may be sent. Any other host is refused before a request is made. There is no registration.
- **Lifetimes:** a code 60 seconds and one use, an access token an hour, a refresh token 30 days. A refresh returns the same refresh token until under 7 days are left, then a new one, and the old one works until it expires. If an answer is lost on the way, the person stays signed in.
- **The invite list still decides.** Each call to `/mcp` and each request for a token asks it, with the same 60-second memory as every other route. A refresh token used by someone no longer invited is deleted, so it doesn't work if they are invited again.
- **At most 30 codes and tokens an hour for one person** in one process, because each is a Firestore document. Normal use is one an hour for each connection.
- **No batches.** The SDK still runs many calls sent in one body for older clients, which the limit would count as one call, so the API refuses them.
- **The official Go SDK** (`github.com/modelcontextprotocol/go-sdk`) speaks the protocol, without sessions, so any API instance can answer any call. The token check in front of it is ours: the SDK's answers 500 when the invite list can't be read and uses the real clock.
- **Off without `MEDI_PUBLIC_URL`.** The site's address is the token issuer. Without it none of these routes exist.

## Alternatives

- **Firebase tokens on `/mcp`:** Claude can't get one, and one that leaked would open the whole API.
- **Signed tokens (JWT) with no store:** no Firestore read on each call, but a signing key to keep and no way to end a token early.
- **A new refresh token every time:** the usual advice, because it shows when a stolen one is used. But if one answer is lost, the person must connect again.
- **An outside sign-in service:** another account and trust boundary, for about 10 people.
- **Dynamic client registration:** an open route that writes to the database, for clients Medi doesn't want.

## Consequences

- Each call to `/mcp` reads one Firestore document. One process looks up at most 120 a minute, real or made up.
- Nobody can end one connection from Medi yet. Taking the person off the invite list stops it within a minute; so does [deleting their tokens by hand](../../runbooks/end-claude-connection.md) ([R-MEDI-830](../../security/risks/R-MEDI-830.md)).
- Expired grants stay in Firestore until a TTL policy (Firestore's own clean-up rule) on `expiresAt` is added, but are refused all the same. MEDI-830 leaves the policy to a ticket of its own, because it changes `infra/`. Until then the hourly cap bounds the growth: at most 720 small documents a day for one person, and about 24 for one connection in normal use.
- If Claude moves its client document to another host, `internal/mcpauth/clients.go` needs a change.
