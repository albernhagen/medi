---
id: R-MEDI-830
severity: low
status: open
owner: Andy
---

**Risk:** Someone who steals a refresh token from Claude can make access tokens for 30 days, and in the last 7 get a new refresh token, so for as long as the person stays invited. Medi can't tell, because a refresh token is used more than once by design, and nobody can end a single connection from the site.

**Mitigation / next step:** The tokens open only `/mcp`, whose tools read an email, an owner flag, the person's own saved areas, public data and, for one of CAIC's readers, CAIC's text and records ([R-MEDI-834](R-MEDI-834.md)). One tool, `save_area`, can add a saved area and nothing else ([R-MEDI-835](R-MEDI-835.md)). Taking the person off the invite list stops every call and every new token within 60 seconds, and a refresh token used after that is deleted. One that isn't used in that time works again if the person is invited again within its 30 days, so delete their tokens first. To end a connection but keep the person invited, follow [End someone's Claude connection](../../runbooks/end-claude-connection.md). Next: a "Connected apps" list with a Disconnect button (MEDI-869). This file used to ask for that button before any tool could change something. `save_area` shipped first because Andy asked for adding areas through Claude on 2026-12-31: it can only add, and the runbook ends a connection by hand.

Part of [Claude's sign-in](../mcp-sign-in.md).
