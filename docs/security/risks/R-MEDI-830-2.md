---
id: R-MEDI-830-2
severity: low
status: open
owner: Andy
---

**Risk:** Anyone who can reach `/mcp` or `POST /oauth/token` can send 120 tokens a minute, made up or real, which uses up one process's lookups. Until the minute ends, real calls from Claude get 503 `temporarily_unavailable`. The rest of the site is not affected.

**Mitigation / next step:** The cap is on purpose: it bounds Firestore reads, which cost money. Neither route can be reached from outside until the web server passes them on. That ticket should limit requests by address before they reach the API.

Part of [Claude's sign-in](../mcp-sign-in.md).
