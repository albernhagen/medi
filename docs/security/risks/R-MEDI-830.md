---
id: R-MEDI-830
severity: low
status: open
owner: Andy
---

**Risk:** Someone who steals a refresh token from Claude can make access tokens for 30 days, and in the last 7 get a new refresh token, so for as long as the person stays invited. Medi can't tell, because a refresh token is used more than once by design, and nobody can end a single connection from the site.

**Mitigation / next step:** The tokens open only `/mcp`, whose tools can only read: an email, an owner flag, public data and, for one of CAIC's readers, CAIC's text and records ([R-MEDI-834](R-MEDI-834.md)). Taking the person off the invite list stops every call and every new token within 60 seconds, and a refresh token used after that is deleted. One that isn't used in that time works again if the person is invited again within its 30 days, so delete their tokens first. To end a connection but keep the person invited, follow [End someone's Claude connection](../../runbooks/end-claude-connection.md). Add a "Connected apps" list with a Disconnect button before a tool can change anything.

Part of [Claude's sign-in](../mcp-sign-in.md).
