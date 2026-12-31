---
id: R-MEDI-609
severity: low
status: open
owner: Andy
---

**Risk:** The Status section can say a job worked for up to 26 hours after its schedule stops, so the owner may trust it too long.

**Mitigation / next step:** Accept. The line always shows when the last run finished. Alert emails come sooner for failed runs: after one failed run of the morning email or the forecast check, and after 3 failed runs in 4 hours of the video job. The morning email also has an alert for no good run in 23 hours.

Part of [admin status](../admin-status.md).
