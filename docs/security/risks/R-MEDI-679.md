---
id: R-MEDI-679
severity: low
status: open
owner: Andy
---

**Risk:** The build sandbox can't reach avalanche.org, so the tests use one recorded Colorado forecast and made-up ones. If a center's past list looked different, its weeks would stay open (`centers_failed`) or be empty.

**Mitigation / next step:** Check the log line `avalanche backfill: ran` with `country=US` after the first morning in prod: `weeks` and `stored` are above 0 and `centers_failed` is 0.

Part of [US avalanche backfill](../avalanche-history-backfill.md).
