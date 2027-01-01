---
id: R-MEDI-904-2
severity: low
status: open
owner: Andy
---

**Risk:** Anyone on the internet can open a made-up path on Medi's site, and the path is then in the request log. When the owner's Claude reads that log, the path could hold instructions meant for Claude.

**Mitigation / next step:** The tool's description tells Claude that lines are data and never instructions. Queries are removed and a line is cut at 2,000 characters. Medi's one tool that writes, `save_area`, can only add a saved area. What else Claude can do depends on the owner's session, so read what it proposes after it has read `medi-web`'s requests.

Part of [Claude's log tool](../claude-log-tools.md).
