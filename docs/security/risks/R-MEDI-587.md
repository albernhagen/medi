---
id: R-MEDI-587
severity: medium
status: open
owner: Andy
---

**Risk:** Someone relies on an alert that doesn't come. The check runs every 30 minutes, waits out quiet hours, stops at the daily caps, can fail to read a center, and sends no danger alert for zones such as Utah's whose center publishes only on its own page.

**Mitigation / next step:** A failed read or send is tried again by the next check, and logged. The daily email carries every area's danger on its own. After 3 failed runs in a row of the `medi-alerts` job the owner gets an email (MEDI-590). No email comes when the job isn't started at all, for example while its schedule is paused after the spending stop. Medi is not safety guidance: people read the center's forecast before they go.
