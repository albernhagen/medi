# Security: install as an app

Covers the web app manifest and the app icons (MEDI-580, [ADR-0212](../architecture/adr/0212-install-as-app.md)), and the pages the installed app keeps on the device for when there is no signal (MEDI-651, [ADR-0328](../architecture/adr/0328-kept-pages-on-the-device.md)). What they do is in [install-as-app.md](../features/install-as-app.md).

## Entry points

| Entry point                                                                      | Who can reach it | Authn/authz | Note                                           |
| -------------------------------------------------------------------------------- | ---------------- | ----------- | ---------------------------------------------- |
| `GET /manifest.webmanifest`                                                      | Anyone           | None        | Medi's name, start page, two colours and icons |
| `GET /apple-icon`, `/app-icons/icon-192.png`, `icon-512.png`, `maskable-512.png` | Anyone           | None        | The logo as a PNG                              |

## Private pages on the device

The installed app's service worker keeps the HTML of the last Areas page and of the last forecast of each saved area, at most 25. They hold the area names and places, the alerts and forecasts, the AI summary, and CAIC's Regional Discussion for the accounts allowed to read it. They hold no session token: both session cookies are HttpOnly and never in a page. The store is the browser's own for Medi's origin, and isn't encrypted by Medi.

- **Only where Medi was opened as an installed app.** A plain browser tab on a shared computer keeps nothing.
- **Deleted when the session ends.** The worker deletes every kept page before it shows or keeps another one, when a request signs in or out, when the server sends the person to sign-in (also when that answer comes after a kept page showed), and when an answer's `x-medi-account` header names another account or none. The Sign out button and the sign-in page delete them too. A page still loading then isn't kept.
- **Never shared between accounts.** Each kept page notes its account, and pages of two accounts are never in the store together.
- **`x-medi-account`** is a hash of the account's ID, which the browser already gets in a cookie. It is worked out from a token nobody has checked at that point, so it only decides what to delete or keep. The API checks the token before any page has data.
- **The kept page has its own content security policy**, with the nonce it was sent with. That nonce is used again each time the page shows, but its HTML is fixed, so nothing new can use it.
- **The worker sends no request of its own** but for the app's public scripts, styles and fonts.
- **Old avalanche ratings don't show.** They are hidden until the browser has checked their valid time, and a rating with no time counts as over.

## Mitigations in place

- **Nothing private.** The files are the same for everyone and hold only what the public sign-in page shows. They take no input: no query, cookie or header changes them.
- **Exact addresses.** `OPEN_PATHS` names each one, with no prefix. `apps/web/proxy.test.ts` walks `app/`, special files included, and fails when any other address answers without a session.
- **No work per request.** The PNGs are drawn when the image is built, so asking for them in a loop costs what any static file does.
- **Same policy.** They still pass through the proxy and carry the content security policy, whose `default-src 'self'` covers the manifest. No new host.
- **Install steps (MEDI-648).** The head script that keeps Android's install prompt is fixed text apart from one `true` or `false` (whether there is a session cookie), takes no other input, and runs only with the request's nonce. The one stored value is `medi-install-dismissed` = `1`, read only as that exact value. Nothing is sent to a server.
- **Sign-in is unchanged.** The installed app uses the same HttpOnly cookies and 30-day limit, and the same Google flow and checks ([google-sign-in.md](google-sign-in.md)).

## Open risks

| ID         | Risk                                                                                                                                          | Severity | Status | Owner | Mitigation / next step                                                        |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ----------------------------------------------------------------------------- |
| R-MEDI-580 | On an iPhone, Google sign-in may finish outside the installed app, leaving the app signed out. No data leaks: the cookie stays in one browser | low      | open   | Andy  | Check on a real iPhone after the deploy, with the steps in the feature's page |

R-MEDI-651, kept pages on a device whose session ended without Medi knowing, is in [risks/R-MEDI-651.md](risks/R-MEDI-651.md).
