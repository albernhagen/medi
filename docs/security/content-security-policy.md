# Security: content security policy

Covers the browser rule for which hosts a Medi page may load from or send to (MEDI-321, [ADR-0169](../architecture/adr/0169-content-security-policy.md), [ADR-0180](../architecture/adr/0180-terrain-tiles-host.md) for the terrain host): `apps/web/lib/content-security-policy.ts` builds it, `apps/web/proxy.ts` sends it, and `apps/web/app/layout.tsx` puts the nonce on its two inline scripts: the theme script and the install script (MEDI-648).

## Trust boundary

The user's browser. The policy limits what a page can load and where it can send data, even if an attacker gets markup into a page. It changes no sign-in or API check.

| Outside host                                                                          | Directives                           | Why                                                                                                                    | What it learns                                                                                   |
| ------------------------------------------------------------------------------------- | ------------------------------------ | ---------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| `https://tiles.openfreemap.org`                                                       | `img-src`, `connect-src`, `font-src` | Tiles, sprites and map fonts for the Areas page map (MEDI-304)                                                         | The viewer's IP address, browser and the map area viewed; never the account, email or area names |
| `https://elevation-tiles-prod.s3.amazonaws.com`                                       | `img-src`, `connect-src`             | Elevation tiles for the Areas map's shaded terrain (MEDI-516, ADR-0180)                                                | The viewer's IP address, browser and the map area viewed; never the account, email or area names |
| `https://accounts.google.com`                                                         | `form-action`                        | The Google button's form ends in a redirect to Google's sign-in page                                                   | Nothing from the policy itself; the sign-in flow is unchanged (`google-sign-in.md`, ADR-0095)    |
| `https://claude.ai`, `https://claude.com`, `http://localhost:*`, `http://127.0.0.1:*` | `form-action`, on `/connect` only    | The Allow button's form ends in a redirect to Claude, or to a Claude app on the person's computer (MEDI-831, ADR-0343) | The code and state the person allowed; nothing from the policy itself                            |

Every other directive allows only Medi (`'self'`), `data:` and `blob:` URLs, or nothing. `worker-src` and `child-src` allow `blob:` for the map library's workers (`child-src` for browsers older than `worker-src`).

## Mitigations in place

- Enforced, not report-only, on every response the proxy handles: pages, route handlers, server actions and sign-in redirects. Only `/_next/static/` files skip it.
- Scripts run only from Medi or with the request's nonce: 16 bytes from `crypto.getRandomValues`, new for each request. The proxy overwrites any nonce or policy header the browser sent before Next.js reads them.
- `'unsafe-eval'` is added only when `NODE_ENV` is `development` (`next dev`).
- `object-src 'none'`, `base-uri 'self'` and `frame-ancestors 'none'`: no plugins, no `<base>` tag pointing scripts elsewhere, and no other site can frame a Medi page.
- `apps/web/proxy.test.ts` checks the policy on the sign-in, Areas and forecast pages, a sign-in redirect and a server action, and fails if any directive names a host outside the table above, or if any page but `/connect` has its four sources. `apps/web/e2e/connect.spec.ts` presses Allow in Chromium, with and without JavaScript, and fails if the policy blocks the way back to Claude.

## Open risks

| ID           | Risk                                                                                                                                                                   | Severity | Status   | Owner | Mitigation / next step                                                                                             |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | -------- | ----- | ------------------------------------------------------------------------------------------------------------------ |
| R-MEDI-321   | `style-src` allows `'unsafe-inline'`, so injected markup could still add CSS (for example, to restyle a page or probe attribute values). React's `style` prop needs it | low      | open     | Andy  | React renders text, never HTML; move the `style` props to classes or CSS variables set from script if this matters |
| R-MEDI-321-2 | The tile host sees each viewer's IP address and which map area they look at, which can hint at where they ski                                                          | low      | accepted | Andy  | Approved by Andy on 2026-12-29; self-host tiles if that changes                                                    |
