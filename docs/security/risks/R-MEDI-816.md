---
id: R-MEDI-816
severity: low
status: open
owner: Andy
---

**Risk:** A saved area's point, to about 11 m, stays in Firestore `snowpackSummaries` after its last area is deleted. The snowpack in it can't be used once its reading is more than 3 days old.

**Mitigation / next step:** The document names no user, and `firestore.rules` deny every client. Andy decides whether to add a Firestore expiry rule (TTL) on `expiresAt` in `infra/prod/firestore.tf`, as `openMeteoAnswers` has. The field is already written, so it needs no code change.

Part of [snowpack against normal](../snowpack-normals.md).
