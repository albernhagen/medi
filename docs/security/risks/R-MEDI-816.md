---
id: R-MEDI-816
severity: low
status: mitigated
owner: Andy
---

**Risk:** A saved area's point, to about 11 m, stays in Firestore `snowpackSummaries` after its last area is deleted. The snowpack in it can't be used once its reading is more than 3 days old.

**Mitigation / next step:** The document names no user, and `firestore.rules` deny every client. Andy chose on MEDI-836 to add a Firestore expiry rule (TTL) on `expiresAt`, in `infra/prod/firestore.tf`. Once that is applied, Firestore deletes a document that is no longer replaced, usually within a day of `expiresAt`. The daily database backups still hold it for up to 7 days more. Until the apply, nothing is deleted.

Part of [snowpack against normal](../snowpack-normals.md).
