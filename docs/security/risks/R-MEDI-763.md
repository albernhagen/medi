---
id: R-MEDI-763
severity: low
status: open
owner: Andy
---

**Risk:** CAIC's feed of field reports has no documentation. For cracking and collapsing, "None", "Moderate" and "Rumbling" were seen. Any other word counts as a sign, except a few likely spellings of "no" and "unknown", so an unexpected word for "not looked at" would count a report as having cracking or collapsing. Weak layers that come as a list instead of a text are left empty.

**Mitigation / next step:** The answer keeps CAIC's own word as `strength`, so a wrong sign can be seen. After the first collections in prod, look at the stored `signs` and `weakLayers`, and add the missing words to `noSign` and `notSaid` in `caiclog/reports.go`. Then raise `pagedVersion` in `paged.go`.

Part of [CAIC Regional Discussion and avalanches](../caic-regional-discussion.md).
