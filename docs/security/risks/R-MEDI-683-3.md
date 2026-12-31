---
id: R-MEDI-683-3
severity: low
status: open
owner: Andy
---

**Risk:** The range queries and nested field selection are tested on a fake, because the build sandbox has no Firestore emulator. If Firestore refused one, the route would answer 503.

**Mitigation / next step:** Run `go test -tags integration ./internal/avalanchehistory/ ./internal/forecastcheck/ ./internal/summary/...` in `apps/api` with the emulator once.

Part of [area history](../area-history.md).
