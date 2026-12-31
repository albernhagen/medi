---
id: R-MEDI-691-2
severity: low
status: open
owner: Andy
---

**Risk:** CAIC's feed has no documentation. Only the problem name "storm" was seen in it, so another name may be stored with no avalanche problem, and a renamed field would leave records out.

**Mitigation / next step:** The record keeps CAIC's own code for the size, trigger, aspect, elevation and problem. A first page with no usable record counts as a failure, so the source shows as stale. After the first collections in prod, look at the stored `given.problem` values and add the missing ones to `problems` in `caiclog.go`.

Part of [CAIC Regional Discussion and avalanches](../caic-regional-discussion.md).
