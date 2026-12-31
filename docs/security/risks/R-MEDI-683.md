---
id: R-MEDI-683
severity: low
status: open
owner: Andy
---

**Risk:** One signed-in client that asks for seasons in a loop can use up the 50,000 days a UTC day each API process reads. History then fails for everyone until 00:00 UTC, and AI summaries are made without their last 7 days. It costs at most about $0.15 a day for each process.

**Mitigation / next step:** The per-account rate limit slows it. Add a per-account share or a short cache if it happens.

Part of [area history](../area-history.md).
