---
id: R-MEDI-589
severity: medium
status: open
owner: Andy
---

**Risk:** Someone relies on a snow or weather warning alert that doesn't come. Snow alerts stop when no forecast was saved for 12 hours. A Canadian warning that is issued and updated in one night, less than two days after another of the same name, looks like an update of the first and is not told. Environment Canada's colour field (`risk_colour_en`) could not be checked against a live answer when this was built: if its name differs and the alert's name has no colour either, a rise in level is not told.

**Mitigation / next step:** The daily email and the area's page show the snow and every warning on their own. Check one live answer of Environment Canada's `weather-alerts` collection for the field's name. Until then, a Canadian warning that arrives with no colour is logged as `environment canada sent warnings with no colour level`; if every one is, the field's name is wrong. A failed read is logged, and tried again by the next check.
