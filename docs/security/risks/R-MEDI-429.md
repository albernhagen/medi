---
id: R-MEDI-429
severity: low
status: open
owner: Andy
---

**Risk:** `GET /areas/{id}/model-notes` reads one Firestore document for each note, up to 100, and the area's. Adding a note reads as many. A signed-in user with a full area who calls it in a loop can use up the day's 50,000 free reads in about 4 minutes; `GET /areas` allows the same with 25 reads a call.

**Mitigation / next step:** The per-user rate limit (ADR-0172) allows 140 requests a minute, only invited people can sign in, and the project has a budget alert. Reads past the free ones cost a few cents per 100,000.

Part of [notes on the models](../model-notes.md).
