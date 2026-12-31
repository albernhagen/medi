# Security: install as an app

Covers the web app manifest and the app icons (MEDI-580, [ADR-0212](../architecture/adr/0212-install-as-app.md)). What they do is in [install-as-app.md](../features/install-as-app.md).

## Entry points

| Entry point                                                                      | Who can reach it | Authn/authz | Note                                           |
| -------------------------------------------------------------------------------- | ---------------- | ----------- | ---------------------------------------------- |
| `GET /manifest.webmanifest`                                                      | Anyone           | None        | Medi's name, start page, two colours and icons |
| `GET /apple-icon`, `/app-icons/icon-192.png`, `icon-512.png`, `maskable-512.png` | Anyone           | None        | The logo as a PNG                              |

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
