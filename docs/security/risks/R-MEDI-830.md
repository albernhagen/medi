---
id: R-MEDI-830
severity: low
status: open
owner: Andy
---

**Risk:** Someone who steals a refresh token from Claude can make access tokens for 30 days, and in the last 7 get a new refresh token, so for as long as they like. Medi can't tell, because a refresh token is used more than once by design, and nobody can end a single connection from the site.

**Mitigation / next step:** The tokens open only `/mcp`, whose one tool returns an email and an owner flag. Taking the person off the invite list stops every call within 60 seconds; deleting their documents in Firestore's `mcpGrants` ends the connection. Add a "Connected apps" list with a Disconnect button before a tool can change anything.

Part of [Claude's sign-in](../mcp-sign-in.md).
