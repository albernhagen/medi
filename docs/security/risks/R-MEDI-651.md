---
id: R-MEDI-651
severity: low
status: open
owner: Andy
---

**Risk:** Someone who holds a person's unlocked phone, or can read the browser's storage on it, can read the pages the installed app kept, without a connection and without signing in: the names and places of saved areas, their forecasts, and CAIC's Regional Discussion for the few accounts allowed to read it. If the person is taken off the invite list, the copies stay on this one until it next reaches Medi, or 30 days after each was loaded.

**Mitigation / next step:** The phone's own lock and storage encryption protect the copies, as they do the signed-in app itself, which shows the same pages. Sign out deletes them. They hold no token or email address. Accepting this is part of keeping pages at all ([ADR-0334](../../architecture/adr/0334-kept-pages-on-the-device.md)); if CAIC's text must not leave the server, leave the Avalanche view's Regional Discussion out of the copy (`LEFT_OUT` in `apps/web/lib/kept-pages.ts`).
