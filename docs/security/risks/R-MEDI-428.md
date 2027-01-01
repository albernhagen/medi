---
id: R-MEDI-428
severity: low
status: open
owner: Andy
---

**Risk:** An invited user can call `PUT /chart-models` in a loop. Each call is one Firestore write, so in about two and a half hours at the rate limit one account can use up the day's 20,000 free writes.

**Mitigation / next step:** The per-user rate limit allows 140 requests a minute, and only invited people can sign in. R-MEDI-582 in [alert choices](../alert-choices.md) is the same risk with more writes a call.

Part of [the account's choice of chart models](../chart-models.md).
