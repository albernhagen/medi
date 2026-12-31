---
id: R-MEDI-589
severity: low
status: open
owner: Andy
---

**Risk:** Environment Canada doesn't link an update to the warning it updates, so Medi goes by the kind, colour, day and "issued" or "continued" mark. A new warning first seen as "continued" within a day of another of its kind is not told. If Environment Canada marks an update as "issued", also one that lowers the colour, it is told twice. The fields for the kind and colour (`alert_code`, `risk_colour_en`) were not checked against a live answer; without them Medi reads both from the warning's title.

**Mitigation / next step:** Compare the fields and the marks with live answers over one real storm. The daily email lists every warning in force on its own. An alert doesn't replace checking the weather service before a trip.
