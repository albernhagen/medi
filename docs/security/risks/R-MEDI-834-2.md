---
id: R-MEDI-834-2
severity: low
status: open
owner: Andy
---

**Risk:** One person's Claude can ask for the forecast of 600 places a minute (60 calls of 10 places), against 140 requests a minute on the site. A US forecast is kept per zone, about 100 in all. Avalanche Canada's is kept per point and has no daily cap, so 600 different Canadian points are 600 requests. If Avalanche Canada blocked Medi, the site would lose its Canadian forecasts too. Nothing costs money.

**Mitigation / next step:** Only invited people can connect Claude, and the same point asked again is answered from memory. Keep Avalanche Canada's answers per area, or add a daily cap, if its log shows a sweep.

Part of [Claude's avalanche tools](../claude-avalanche-tools.md).
