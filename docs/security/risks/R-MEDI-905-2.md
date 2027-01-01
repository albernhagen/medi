---
id: R-MEDI-905-2
severity: low
status: mitigated
owner: Andy
---

**Risk:** This repo is treated as public, and the terms of the stations' owners are unchecked, so publishing their readings could break those terms. A wrong or hostile answer from Open-Meteo or the Weather Service could also land in the repo.

**Mitigation / next step:** Readings stay in the script's memory. The results file holds only counts, average errors, and each station's ID, name, place and height; the log holds counts. From an answer, only station IDs and names reach the file as text, inside JSON that nothing runs. An unknown unit or an answer with the wrong hours fails the run. A person reviews the PR. Check the owners' terms before anyone stores or shows a reading.

Part of the [ridge wind data workflow](../ridge-wind-data.md).
