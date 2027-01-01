---
id: R-MEDI-897
severity: low
status: open
owner: Andy
---

**Risk:** `GET /me` now reads the caller's units: one Firestore document, and for an account with no choice also its saved areas, up to 25 more. A signed-in user who calls it in a loop can use up the day's 50,000 free reads. `GET /areas` already allowed the same with 25 reads a call.

**Mitigation / next step:** The per-user rate limit (ADR-0172) allows 140 requests a minute, and only invited people can sign in. An account with a saved choice costs one read a call.

Part of [choice of inches or metric](../unit-choice.md).
