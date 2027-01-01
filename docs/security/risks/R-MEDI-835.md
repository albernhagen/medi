---
id: R-MEDI-835
severity: low
status: open
owner: Andy
---

**Risk:** Claude can add saved areas to a person's account. A text it reads in the same chat could talk it into a save, and someone with a stolen token could save some too. Each new area shows on the person's Areas page, goes into their daily email and adds that email's forecast calls. With 25 areas the person can't add another until they delete one. Nothing can be deleted, changed or read from another account.

**Mitigation / next step:** The tool is marked as one that changes something, so Claude's apps can ask the person first. It adds at most up to 25 areas, and the person sees and deletes them on the Areas page. To stop it, follow [End someone's Claude connection](../../runbooks/end-claude-connection.md). If unwanted areas turn up, mark the ones Claude added.

Part of [Claude's area tools](../claude-area-tools.md).
