---
id: R-MEDI-848-2
severity: low
status: open
owner: Andy
---

**Risk:** The Save screen says of a custom place "Only you see it" and "Only you see this name", but the owner can now see the name and a rounded point once another user saves a spot within a mile.

**Mitigation / next step:** Andy decides the wording (`apps/web/app/areas/add-place.ts` and `add-place-sheet.tsx`). MEDI-848 left it unchanged: its scope excluded what users other than the owner see.

Part of [admin status](../admin-status.md).
