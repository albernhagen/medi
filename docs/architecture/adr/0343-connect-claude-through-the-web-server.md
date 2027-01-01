---
title: Claude reaches the API through five open paths on the web server, and a person approves it on /connect
status: proposed
date: 2026-12-31
---

# ADR-0343: Claude reaches the API through five open paths on the web server, and a person approves it on /connect

Adds to [ADR-0143](0143-the-whole-web-portal-needs-sign-in.md) (every web route needs a session): its open list gets five more addresses. Amends [ADR-0169](0169-content-security-policy.md) (the content security policy, the browser's rule for which hosts a page may use) for one page.

## Context

The API can sign Claude in and answer it at `/mcp` ([ADR-0333](0333-mcp-sign-in-for-claude.md)), but it is private: only the web server may call it ([ADR-0085](0085-private-api-behind-the-web-service-and-own-dns-record.md)). Claude calls from Anthropic's servers with a token of its own and no cookie, so a redirect to sign-in means nothing to it. The person who connects Claude does have a session, and has to see what they are allowing (MEDI-831).

## Decision

- **Five exact addresses go straight on to the API:** `/mcp`, `/oauth/token`, `/.well-known/oauth-protected-resource` (also with `/mcp` after it) and `/.well-known/oauth-authorization-server`. They join the open list and answer 401 themselves. `proxy.ts` takes their cookies away before anything else reads them, and renews no session for them.
- **A short list of headers each way.** In: `authorization`, `content-type`, `accept` and `mcp-*`. Back: `content-type`, `www-authenticate`, `retry-after` and `mcp-*`. The body is at most 1 MB. The caller's query is dropped, and the path is fixed text, so nobody can reach another API route this way.
- **An API that can't be reached is 502, never 401.** A 401 makes Claude ask the person to sign in again. Cloud Run's own 401 or 403, which is about the web server's identity token, is a 502 too. The API's own ones carry its codes, as in every other call.
- **Failed calls are limited by address:** 30 answers of 400 or 401 in any 60 seconds on `/mcp` and `/oauth/token` together, then 429 with `Retry-After`. The window slides: a fixed minute would let a second burst start as the first minute ends. Calls that work are never counted, because everyone's calls from Claude come from Anthropic's few addresses. At most 60 calls from one address may wait for the API at once, so a burst can't pass before the first refusal is counted. Together, one address causes at most 89 lookups in any 60 seconds, under the 120 tokens a minute the API looks up. The address is the last entry of `X-Forwarded-For`, the one Google's front end adds; an IPv6 address counts by its first 64 bits.
- **`/connect` is a page behind normal sign-in.** It asks the API about the request before showing anything of it. A refused request shows a message and is never redirected. Allow is a server action, which the API checks again. Cancel is a link to the address the API has just checked.
- **`form-action` gets four sources on `/connect` only:** `https://claude.ai`, `https://claude.com`, and `http://localhost` and `http://127.0.0.1` at any port. Chrome checks a form's redirects against this rule. With Medi's scripts running, the browser goes there from a script, which the rule doesn't cover. Before they load, or without them, the form itself is redirected and Chrome would block it. These are the hosts the API takes clients from, and the one place outside them a code may go.
- **A return path may be longer for `/connect?…`:** up to 4,000 characters once encoded, where others stop at 512. On the way to Google it travels in one cookie, and browsers drop a cookie over 4,096 bytes.

## Alternatives

- **Making the API public:** the web server would stop being the only way in, and every API route would need limits for strangers.
- **A rewrite in Next.js's settings:** it can't add the identity token, drop the cookies or count failures.
- **Any https host in `form-action`, or none of the rule on `/connect`:** simpler, but markup injected into that page could then send a form anywhere. The list has to change if Claude moves, as the API's own list does.
- **A page in between that sends the browser on by itself:** no wider rule needed, but the code would sit in a page of Medi's.
- **Counting every call by address:** Anthropic's shared addresses would block everyone at once.

## Consequences

- Strangers can now reach five API routes. What each does without a token is in [mcp-sign-in.md](../../security/mcp-sign-in.md).
- Someone who makes 30 calls fail in a minute from an address Anthropic uses, through Claude itself, makes Claude wait for everyone who shares that address, for up to a minute. Many addresses together can still use up the API's 120 lookups ([R-MEDI-830-2](../../security/risks/R-MEDI-830-2.md)).
- The count is in the web server's memory. That is enough while it runs as one instance.
- If Claude sends people back to a new host, `CONNECT_HOSTS` in `apps/web/lib/content-security-policy.ts` changes with the API's `clients.go`.
