---
id: R-MEDI-809
severity: low
status: open
owner: Andy
---

**Risk:** One signed-in client that asks for many different points can use up the 5,000 calls each API process makes to NOAA's snow service in a UTC day. Until 00:00 UTC the snow map then shows only tiles and points already in memory, for everyone. While NOAA is slow, such a client can also keep others waiting for one of the two turns, and each waiting request holds one of the API's 40 places for up to 12 seconds. Claude's `get_estimated_snow` is faster still: 60 calls a minute of 10 places ask for 600 points, two calls to NOAA each, so one person's Claude can use up the day in about 5 minutes. Nothing costs money.

**Mitigation / next step:** The per-account rate limits (140 requests a minute on the site, 60 calls for Claude) slow it, and the cap protects NOAA. Add a per-account share if it happens.

Part of [snow map](../snow-map.md) and [Claude's snowpack tools](../claude-snowpack-tools.md).
