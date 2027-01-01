---
id: R-MEDI-830-2
severity: low
status: mitigated
owner: Andy
---

**Risk:** Anyone can send made-up tokens to `/mcp` or `POST /oauth/token`. If 120 a minute reach the API they use up one process's lookups, and until the minute ends real calls from Claude get 503 `temporarily_unavailable`. The rest of the site is not affected.

**Mitigation / next step:** Since MEDI-831 the web server, the only way in, limits failed calls by address: after 30 answers of 400 or 401 in any 60 seconds the address gets 429, and at most 60 of its calls wait for the API at once. One address can't reach 120. Two things are left. Callers from two or more addresses together still can, by each sending many calls at once. And someone who makes 30 calls fail from an address Anthropic uses, through Claude itself, makes everyone's calls from that address wait for up to a minute. Both only delay Claude, and both end within a minute of the last try. If it happens, count calls without a token apart from the others, or give tokens that worked lately a share of the lookups of their own.

Part of [Claude's sign-in](../mcp-sign-in.md).
