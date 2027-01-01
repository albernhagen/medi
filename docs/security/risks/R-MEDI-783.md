---
id: R-MEDI-783
severity: low
status: open
owner: Andy
---

**Risk:** Someone waits for a follow-up to their daily email that doesn't come. The avalanche one needs the digest's record of what the email carried. It is missing when Firestore refuses the write, when the run is killed right after the send, or when Resend says it had sent the email before. The video one leaves out an area whose county has no summary 30 minutes after the first one was stored, or whose place lookup failed until then. It waits while a county has not been looked up at all, so lookups that keep failing for one person's points can hold it back from people after them until the video is too old to show. Either follow-up can be stopped all day once 10 alert emails have gone.

**Mitigation / next step:** The email itself says when the avalanche forecast was not out and to check the center. The area's page shows today's forecast and the video's summary. The digest logs `could not record what the email carried`.
