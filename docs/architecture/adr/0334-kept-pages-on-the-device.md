---
title: The installed app keeps still copies of the last Areas page and forecasts on the device
status: proposed
date: 2026-12-31
---

# ADR-0334: The installed app keeps still copies of the last Areas page and forecasts on the device

Replaces the "no service worker, offline pages" rule of [ADR-0212](0212-install-as-app.md) and the "no `fetch` handler, no store" rule of [ADR-0303](0303-service-worker-for-phone-notifications.md). The rest of both stays.

## Context

People read Medi at trailheads and on passes, where there is often no signal. The installed app then showed the phone's own error screen, even for a forecast read an hour earlier. ADR-0212 and ADR-0303 left offline pages out, because a service worker (a script the browser runs between the page and the network) that keeps signed-in pages can show them after sign-out, or to the next person.

Two things make a plain copy of the server's answer a poor thing to keep. Most new data reaches an open app through Refresh and the sub nav, which load data and not a page, so the copy would be older than what the person last saw. And a kept page that runs Medi's scripts tries to refresh itself, fails, and still has an avalanche danger rating that may be out of date.

## Decision

- **The copy is made from the page on screen,** once every part of it has loaded, and again after each Refresh or change of view. It asks Medi for nothing. A load that fails, is cut off or redirects never gets that far, so the earlier copy stays.
- **It is a still copy:** no scripts of Medi's, no map, no controls that need Medi. The one script it gets is the service worker's own.
- **The network comes first, always.** The copy shows only when the network fails, or hasn't started to answer in 5 seconds. With no copy, a failed network gets Medi's own page; a slow one is waited for.
- **What can go out of date is marked by the server** with its valid time (`components/until-expiry.tsx`). The copy keeps those parts apart, and the worker puts each in only while its time hasn't passed.
- **Pages belong to one session.** `proxy.ts` names the session's account on each answer (`x-medi-account`: the hash of the user ID the navigation already uses, or `none`). The worker compares it before it hands the answer on, and deletes everything kept when it differs. When Firebase didn't answer a renewal the header says `unknown`, and the copies stay: that session may go on. Sign-out deletes everything too. After 30 days, when a session without use ends, a copy is no longer shown.
- **Only the installed app keeps pages,** not a browser tab: at most the 25 areas a person can save, each with the views opened, and one Areas page.

## Alternatives

- **Keep the server's HTML answer:** simple, and the usual way, but it misses Refresh and view changes, and needs Medi's scripts to show all its parts. See Context.
- **Keep the API's data and draw the pages in the browser:** the pages are drawn on the server and the browser never gets the API's answers ([ADR-0032](0032-web-calls-api-from-the-server.md)). It would be a second way to draw every page.
- **Fetch all saved areas in the background:** out of scope, and it would spend API calls on forecasts nobody opened.
- **Delete kept pages at every visit to sign-in, with no header:** misses an account that changes without that page, and deletes the copies of someone who only looks at which account is signed in.
- **Hide old danger with a script in the page:** the rating would show until the script ran.

## Consequences

- Private pages are stored on the phone, among them CAIC's Regional Discussion for the accounts allowed to read it ([security](../../security/install-as-app.md), R-MEDI-651).
- A new part of a page that shows avalanche danger must be marked with its valid time, or a kept page shows it too long. The browser test looks for any danger colour left.
- Charts in a kept page show the hour they were on and don't answer a touch.
- A change to what the store holds needs a new store name in `public/sw.js`; the old store is then deleted.
