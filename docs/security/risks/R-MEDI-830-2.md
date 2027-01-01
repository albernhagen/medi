---
id: R-MEDI-830-2
severity: low
status: mitigated
owner: Andy
---

**Risk:** Calls to `/mcp` and `POST /oauth/token` can use up the 120 tokens a minute one API process looks up, with made-up tokens or with valid ones. Until the minute ends, real calls from Claude then get 503 `temporarily_unavailable`. The rest of the site is not affected.

**Mitigation / next step:** Two limits make this harder. Since MEDI-831 the web server, the only way in, limits failed calls by address: after 30 answers of 400 or 401 in any 60 seconds the address gets 429, and at most 60 of its calls wait for the API at once. One address can't reach 120 with failed calls. Since MEDI-880 the API looks one token up at most 60 times a minute, so one token sent over and over leaves the other 60 for everyone else. Three things are left:

- Callers with made-up tokens at two or more addresses together can still reach 120, each by sending many calls at once.
- Someone who makes 30 calls fail from an address Anthropic uses, through Claude itself, makes everyone's calls from that address wait for up to a minute.
- The limit is per token, not per person. Someone with a connection holds an access token and a refresh token, and each refresh gives another access token (up to 30 codes and tokens an hour). Two valid tokens sent 60 times each use all 120. Only an invited person, or someone who took their tokens, can do this.

The first two only delay Claude and end within a minute of the last try. The third lasts as long as the calls keep coming. To stop it, [delete that person's tokens](../../runbooks/end-claude-connection.md), which turns their calls into failed ones that the limit by address covers. If it happens, give each person a share of the lookups, or count calls without a token apart from the others.

Part of [Claude's sign-in](../mcp-sign-in.md).
