---
id: R-MEDI-683-2
severity: low
status: open
owner: Andy
---

**Risk:** A signed-in person can probe points and learn where some account saved an area, to about 1 km, since when, and on which days someone opened it (`hasSummary`).

**Mitigation / next step:** Accounts are invited friends. Places users save are no longer offered to others (MEDI-842), so this is no longer something everyone can see anyway. If accounts open to strangers, answer `hasSummary` only for points the account has saved.

Part of [area history](../area-history.md).
