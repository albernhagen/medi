---
id: R-MEDI-692
severity: low
status: open
owner: Andy
---

**Risk:** One signed-in client that asks the avalanche map for a new box each time can read up to 536 Firestore documents a request, or 1,537 with field reports (MEDI-813). At the rate limit of 140 requests a minute that is 75,000 or 215,000 reads a minute, more than the free 50,000 a day, and about 3 or 8 US dollars an hour.

**Mitigation / next step:** Only invited people can sign in, the rate limit applies, and the same request is answered from memory for 5 minutes. The budget alert reports the cost. Add a daily cap on the reads if it happens.

Part of [avalanche activity](../avalanche-activity.md).
