---
id: R-MEDI-683-3
severity: low
status: mitigated
owner: Andy
---

**Risk:** The unit tests check the range queries and nested field selection on a fake. If Firestore refused one, the route would answer 503.

**Mitigation / next step:** The `firestore-emulator` CI job runs the same queries against the Firestore emulator on every pull request (the `TestEmulator_...` tests in `internal/avalanchehistory`, `internal/forecastcheck` and `internal/summary/firestoresummaries`). The emulator can still differ from the real Firestore.

Part of [area history](../area-history.md).
