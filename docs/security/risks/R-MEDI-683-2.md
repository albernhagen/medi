---
id: R-MEDI-683-2
severity: low
status: open
owner: Andy
---

**Risk:** A signed-in person can probe points and learn where some account saved an area, to about 1 km, since when, and on which days someone opened it (`hasSummary`).

**Mitigation / next step:** Accounts are invited friends. Shared places near a point are already offered to everyone (`GET /places/nearby`). If accounts open to strangers, answer `hasSummary` only for points the account has saved.

Part of [area history](../area-history.md).
