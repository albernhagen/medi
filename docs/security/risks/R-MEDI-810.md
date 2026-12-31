---
id: R-MEDI-810
severity: low
status: open
owner: Andy
---

**Risk:** One signed-in client that asks the station map for points all over the West can use up the 1,000 SNOTEL readings calls each API process makes in a UTC day. The map then shows SNOTEL as failed for everyone until 00:00 UTC. The station table and the depth chart keep working, and nothing costs money.

**Mitigation / next step:** The per-account rate limit (140 requests a minute) slows it and the cap protects the source. Add a per-account share if it happens.

Part of [snow stations](../snow-stations.md).
