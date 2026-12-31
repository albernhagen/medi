# Security: install as an app

Covers the web app manifest and the app icons (MEDI-580, [ADR-0212](../architecture/adr/0212-install-as-app.md)), and the pages the installed app keeps on the device (MEDI-651, [ADR-0334](../architecture/adr/0334-kept-pages-on-the-device.md)). What they do is in [install-as-app.md](../features/install-as-app.md) and [offline-pages.md](../features/offline-pages.md).

## Entry points

| Entry point                                                                      | Who can reach it                 | Authn/authz                                                 | Note                                           |
| -------------------------------------------------------------------------------- | -------------------------------- | ----------------------------------------------------------- | ---------------------------------------------- |
| `GET /manifest.webmanifest`                                                      | Anyone                           | None                                                        | Medi's name, start page, two colours and icons |
| `GET /apple-icon`, `/app-icons/icon-192.png`, `icon-512.png`, `maskable-512.png` | Anyone                           | None                                                        | The logo as a PNG                              |
| Messages to the service worker: keep this page, delete every page                | Medi's own pages in that browser | The page is kept only for the account the last answer named | The worker ignores one from any other origin   |

## What is kept on the device

Only in the installed app, in the browser's own storage (the cache `medi-kept-1`), not encrypted by Medi:

- the last Areas page: the area names, their snow, wind and danger;
- for each saved area, the last copy of each forecast view opened: its name and point, the forecast, the avalanche center's text and the AI summary. For the few accounts allowed to read it, that includes **CAIC's Regional Discussion** ([caic-regional-discussion.md](caic-regional-discussion.md));
- a hash of the user ID, to tell accounts apart, and the styles and fonts the pages use.

Never kept: the session or refresh token (HttpOnly cookies that no script can read), the email address, map tiles, and any other page (Alerts, Admin, invites, places that aren't saved).

## Mitigations in place

- **Kept pages go with the session.** Sign out deletes them all. So does the first answer from Medi that shows no session, a session the API refused, or another account, before that answer shows. An answer that comes after a kept page showed counts too: the worker follows its redirect once to see whether it ends at sign-in. A renewal Google didn't answer is not an ended session, so the copies stay until an answer says (at most 30 days from when each was loaded). A page that was still loading at sign-out isn't kept afterwards. A copy still on screen reloads and is gone.
- **Kept pages end with the session even offline.** One loaded 30 days ago or more is never shown: a session without use ends then.
- **One account at a time.** The worker keeps a page only when it comes from the account the last answer named.
- **Only the installed app keeps pages.** A browser tab, such as one on a shared computer, stores none.
- **A kept page can't act.** It has none of Medi's scripts and no way to send a form. Its own policy allows one script with a fresh nonce, Medi's styles, and requests to Medi only. So markup that got into a page can't run from the copy either.
- **No old danger rating.** When the avalanche forecast's valid time passes, the worker leaves out its ratings, colours, text and the AI summary before the page shows, and the page's script removes them if it was already open. A part whose valid time is unknown is never shown.
- **Capped.** At most 25 areas, one Areas page, and 8 million characters a page. A deleted area's copies go when Areas next loads.
- **No extra requests.** The copy is made from the page on screen. Keeping one asks only for Medi's own styles and fonts, which need no session; the worker refuses any other address a message names. Following a late redirect is one request, made only to check the session.
- **Nothing private in the open files.** The manifest and icons are the same for everyone and hold only what the public sign-in page shows. They take no input: no query, cookie or header changes them.
- **Exact addresses.** `OPEN_PATHS` names each one, with no prefix. `apps/web/proxy.test.ts` walks `app/`, special files included, and fails when any other address answers without a session.
- **No work per request.** The PNGs are drawn when the image is built, so asking for them in a loop costs what any static file does.
- **Same policy.** They still pass through the proxy and carry the content security policy, whose `default-src 'self'` covers the manifest. No new host.
- **Install steps (MEDI-648).** The head script that keeps Android's install prompt is fixed text apart from one `true` or `false` (whether there is a session cookie), takes no other input, and runs only with the request's nonce. The one stored value is `medi-install-dismissed` = `1`, read only as that exact value. Nothing is sent to a server.
- **Sign-in is unchanged.** The installed app uses the same HttpOnly cookies and 30-day limit, and the same Google flow and checks ([google-sign-in.md](google-sign-in.md)).

## Open risks

[R-MEDI-651](risks/R-MEDI-651.md) covers someone else holding the unlocked phone.

| ID         | Risk                                                                                                                                          | Severity | Status | Owner | Mitigation / next step                                                        |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ----------------------------------------------------------------------------- |
| R-MEDI-580 | On an iPhone, Google sign-in may finish outside the installed app, leaving the app signed out. No data leaks: the cookie stays in one browser | low      | open   | Andy  | Check on a real iPhone after the deploy, with the steps in the feature's page |
