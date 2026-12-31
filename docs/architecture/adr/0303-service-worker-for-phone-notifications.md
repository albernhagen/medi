---
title: A service worker shows notifications and keeps nothing, and its script answers without sign-in
status: proposed; its "no fetch handler, keeps nothing" superseded by ADR-0328
date: 2026-12-31
---

# ADR-0303: A service worker shows notifications and keeps nothing, and its script answers without sign-in

## Context

Web Push ([ADR-0251](0251-web-push-notifications.md)) hands a notification to a service worker: a script the browser keeps and runs when no page is open. MEDI-588 adds the switch that signs a device up, so Medi needs one. [ADR-0212](0212-install-as-app.md) had left it out.

A service worker can also answer page requests from its own store. In Medi that would keep signed-in pages on the device after sign-out. A browser also checks the script for updates without always having a session, and refuses an update that comes back as a redirect, which is what every closed address gives ([ADR-0143](0143-the-whole-web-portal-needs-sign-in.md)).

Browsers also drop a sign-up at times, and one phone can be used by two people.

## Decision

- **The worker does two things:** it shows the pushed message, and a tap opens its page. It has no `fetch` handler and uses no store. A test runs the real script and fails if it listens for anything else.
- **A tap opens only Medi's own pages.** Any other address, or none, opens Areas.
- **`/sw.js` joins `OPEN_PATHS`** by its exact address. It is a plain file in `apps/web/public`, the same for everyone. This extends the open lists of ADR-0143 and ADR-0212.
- **The browser remembers whose sign-up it is:** the device's id and a hash of the account, in localStorage. A page load compares that with the API's list, only where notifications were turned on.
  - The browser dropped or changed its sign-up, or Medi has a new signing key: the page makes a new one in place of the old.
  - The API no longer lists an unchanged sign-up: the person removed it from another device, so it stays off.
  - Another account is signed in: the browser ends the first person's sign-up. The new person's stays off until they turn it on.
- **Turning on always makes a new sign-up,** so two people never share one.
- **Sign-out ends it twice:** the server removes the device from the API while the session still works, waiting at most 3 seconds, and the browser ends its own sign-up. Either alone stops the notifications.

## Alternatives

- **Send again whenever the API doesn't list the device** (as MEDI-588 first said): it would undo a Remove pressed on another device, and sign a second person up without asking.
- **No worker, only Declarative Web Push:** it needs none, but only Safari has it.
- **Offline pages from the same worker:** out of scope, and they would keep signed-in pages on the device.
- **Leaving `/sw.js` behind sign-in:** its updates would fail for anyone signed out.

## Consequences

- One more address answers without a session. It holds no data and takes no input.
- Offline pages would need a new ADR.
- A page load where notifications are on makes two more small API calls.
- Someone whose session ends by itself keeps their notifications on that device (R-MEDI-588).
