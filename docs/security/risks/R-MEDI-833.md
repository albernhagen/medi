---
id: R-MEDI-833
severity: low
status: open
owner: Andy
---

**Risk:** One person's Claude can ask for the snowpack of 600 places a minute (60 calls of 10 places), against 140 requests a minute on the site. SNOTEL's station readings have no daily cap, only a cache of an hour, so a sweep across the West can ask for about 900 stations twice an hour, once for water and once for depth. `list_snow_stations` also spends the Maps tab's 1,000 SNOTEL calls a day ([R-MEDI-810](R-MEDI-810.md)). If SNOTEL blocked Medi, the site would lose its US stations too. Nothing costs money.

**Mitigation / next step:** Only invited people can connect Claude, each station is asked at most once an hour for each kind of reading, and British Columbia's and Alberta's clients keep their daily caps. Add a daily cap to SNOTEL's readings if a sweep happens; that is the same step as for R-MEDI-285 in [snow stations](../snow-stations.md).

Part of [Claude's snowpack tools](../claude-snowpack-tools.md).
