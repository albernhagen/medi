---
id: R-MEDI-832
severity: low
status: open
owner: Andy
---

**Risk:** One person's Claude can ask for the forecast of 600 places a minute (60 calls of 10 places), against 140 requests a minute on the site. Claude's share stops the Open-Meteo calls after about 180 new places a day, but each new point is looked up first at OpenStreetMap's Nominatim and USGS, which have no daily cap in Medi. Nominatim asks for at most one request a second. If it blocked Medi, no page could open a new point. Nothing costs money.

**Mitigation / next step:** Only invited people can connect Claude, 4 places are looked up at a time, and a point's answers are kept for 30 days while the API runs. Add a cap on new points to Claude's location service if a sweep happens.

Part of [Claude's weather tools](../claude-weather-tools.md).
