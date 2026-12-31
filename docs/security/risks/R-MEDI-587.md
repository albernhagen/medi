---
id: R-MEDI-587
severity: medium
status: open
owner: Andy
---

**Risk:** Someone relies on an alert that doesn't come. The check runs only from 05:30 to 07:30 Colorado time for now, waits out quiet hours, stops at the daily caps, can fail to read a center, and sends no danger alert for zones such as Utah's whose center publishes only on its own page.

**Mitigation / next step:** A failed read or send is tried again by the next check, and logged. The daily email carries every area's danger on its own. MEDI's next ticket runs the check all day. Medi is not safety guidance: people read the center's forecast before they go.
