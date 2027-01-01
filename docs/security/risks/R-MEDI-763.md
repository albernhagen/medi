---
id: R-MEDI-763
severity: low
status: open
owner: Andy
---

**Risk:** CAIC's feed of field reports has no documentation. Only some of its words for cracking and collapsing are known. Any word other than "None", "No" and a few for "not known" counts as a sign, so another word for "nothing seen" would show cracking or collapsing that nobody saw.

**Mitigation / next step:** The error is on the careful side, and the answer gives CAIC's own word as the strength. After the first collections in prod, look at the stored `signs[].strength` values and add the missing ones in `signs` in `caiclog/reports.go`.

Part of [CAIC Regional Discussion and avalanches](../caic-regional-discussion.md).
