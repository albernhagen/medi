---
title: The installed app's service worker keeps the last Areas page and forecasts on the device
status: proposed
date: 2026-12-31
---

# ADR-0328: The installed app's service worker keeps the last Areas page and forecasts on the device

## Context

At a trailhead there is often no signal, and the installed app then shows the phone's own error page, even for a forecast read an hour before. [ADR-0212](0212-install-as-app.md) ruled out a service worker and offline pages. [ADR-0303](0303-service-worker-for-phone-notifications.md) added a service worker (a script the browser runs between the page and the network) for notifications only, and said offline pages need a new decision. MEDI-651 asks for them.

## Decision

This replaces ADR-0212's "no service worker, offline pages" rule, and ADR-0303's rule that the worker answers no request and keeps nothing.

- **What is kept:** the HTML of the last loaded `/areas`, and of the last loaded forecast page of each saved area, whichever view it was. At most 25 forecasts. Also the app's own scripts, styles, fonts and icons.
- **Only from what the person loaded.** The worker copies the answer to a full page load. It never asks for a page itself.
- **Only in the installed app.** The page turns keeping on when it runs from its own icon. On Android and desktop, where the installed app and the browser share storage, tabs of that browser then keep pages too.
- **The network first.** A kept page shows only when the network fails or hasn't started to answer in 5 seconds. A late answer still replaces the kept copy. With no kept copy, a slow network is waited for, and the page that says nothing was kept shows only when the network fails, as MEDI-651 asks.
- **One account.** `proxy.ts` sends `x-medi-account`, a hash of the account's ID, on every answer. When it differs from the kept pages' own, the worker deletes them all before it shows the answer. It also deletes them on any request that signs in or out, or that the server sends to sign-in, also when that answer comes after the 5 seconds.
- **The page checks the avalanche forecast's valid time itself.** A saved area's page carries each avalanche part twice, as it is now and as it will be once the forecast is over. On a kept page the browser picks, and hides those parts until it has checked.
- **"Today" lasts until midnight.** On a later day, ratings that are still valid move to the day they are for or show only their date. The map has no date for a rating, so it shows none.

## Alternatives

- **Keep the API's answers and draw the page in the browser:** a second way to draw every page, and it would need the API's data in the browser, which [ADR-0032](0032-web-calls-api-from-the-server.md) avoids.
- **Have the worker cut old ratings out of the HTML:** it would break without notice when the markup changes.
- **Keep every view of a forecast:** up to 175 pages in place of 25, or extra requests for views never opened.
- **Encrypt the pages:** the key would be on the same device.

## Consequences

- Private pages are on the device until sign-out, or until Medi learns that the session ended (R-MEDI-651 in [the security notes](../../security/install-as-app.md)).
- A refresh in place, or a move between a forecast's views, isn't a full page load, so it doesn't renew the kept copy.
- The first page after installing isn't kept: the worker starts after it.
- A part of the forecast page that goes by the avalanche forecast must be drawn through `app/forecast/while-valid.tsx`.
