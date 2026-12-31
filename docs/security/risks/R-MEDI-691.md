---
id: R-MEDI-691
severity: low
status: accepted
owner: Andy
---

**Risk:** Medi reads the avalanche feed of the Colorado Avalanche Information Center (CAIC) in bulk and keeps its records for good. CAIC doesn't document the feed, and its terms prohibit robots and reuse without permission. CAIC may object or block Medi's address.

**Mitigation / next step:** Andy accepted this on 2026-12-30, for the named accounts only. Medi reads at most 10 pages in 30 minutes and stops when CAIC refuses. If CAIC objects, follow [the runbook](../../runbooks/caic-readers.md).

Part of [CAIC's avalanches](../caic-regional-discussion.md#caics-avalanches).
