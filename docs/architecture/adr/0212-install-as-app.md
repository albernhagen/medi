---
title: Medi installs as an app from a web manifest, and the manifest and icons answer without sign-in
status: proposed; its "no service worker, offline pages or notifications" superseded by ADR-0303 (notifications; also extends its open list with /sw.js) and ADR-0328 (offline pages)
date: 2026-12-31
---

# ADR-0212: Medi installs as an app from a web manifest, and the manifest and icons answer without sign-in

## Context

People open Medi on a phone, inside a browser's bars. A phone can put a web site on its home screen and open it full screen, but only if the site has a web app manifest (a small file naming the app, its start page and icons) and PNG icons. MEDI-580 asks for that.

Browsers fetch the manifest and the icons without the session cookie. [ADR-0143](0143-the-whole-web-portal-needs-sign-in.md) sends every such request to sign-in, so a browser would find neither.

## Decision

- **A manifest, not a store app.** The installed app is the same site, session and pages. It opens `/areas`, and its scope is the whole site, so the return from Google's sign-in page is inside it. No service worker, offline pages or notifications.
- **Five more open addresses.** `OPEN_PATHS` gains `/manifest.webmanifest`, `/apple-icon`, `/app-icons/icon-192.png`, `/app-icons/icon-512.png` and `/app-icons/maskable-512.png`. Each is an exact address, not a prefix. They hold only Medi's name, colours and logo, which the sign-in page already shows. This extends ADR-0143's open list; its other rules stay.
- **Icons are drawn from the logo's paths at build time**, with `ImageResponse` from `next/og`, which ships with Next.js. The logo keeps one source, no binary files are committed, and a request without a session never makes the server draw an image.
- **Pages reach the screen's edges** (`viewport-fit=cover`), and the styles keep them clear of the notch and home bar.

## Alternatives

- Opening everything under `/app-icons/`: shorter, but a page added there later would be public by accident.
- Letting the proxy skip these files: they would lose the content security policy, and the open list would be in two places.
- PNG files in `public/`: simple to serve, but a second copy of the logo to keep in step.

## Consequences

- The test that walks `app/` now counts the manifest and icon files too, so its list names every address of the app that answers without a session.
- The manifest's `id` (`/`) can't change without making a second app on every device.
- Browsers keep an icon for a day. Whether an installed icon then changes is up to the phone.
- Only a real iPhone can show that Google sign-in returns to the app. If it doesn't, sign-in there needs a decision of its own.
