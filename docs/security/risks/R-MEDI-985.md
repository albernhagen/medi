---
id: R-MEDI-985
severity: low
status: mitigated
owner: Andy
---

**Risk:** Claude puts a unit beside a snow amount that Chris Tomer said without one, and picks the wrong one. A reader could take centimeters for inches.

**Mitigation / next step:** The prompt allows a unit only when the transcript makes clear which he means, and otherwise asks for no amount. Code leaves out amounts with no unit, but can't tell whether an added unit is right. The block is labelled as AI and links to the video, and the avalanche center's danger does not depend on it.

Part of [what Chris Tomer says](../tomer-video-summary.md).
