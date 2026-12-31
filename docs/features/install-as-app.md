# Install Medi as an app

A person can put Medi on a phone's home screen or a computer's app list and open it from its own icon, full screen, with no browser bars (MEDI-580, [ADR-0212](../architecture/adr/0212-install-as-app.md)). It is the same web site with the same sign-in, not a separate app from a store.

One in, one out: nothing is replaced, because this adds no screen.

## Product

### Install it

Open <https://medi.andybernhagen.com> first. The sign-in page is enough: you can install before you sign in. Menu names vary a little between browser versions.

- **iPhone (Safari):** press Share, then **Add to Home Screen**. If there is an "Open as Web App" switch, leave it on. Press **Add**.
- **Android (Chrome):** open the ⋮ menu, press **Add to Home screen** or **Install app**, then **Install**.
- **Desktop (Chrome):** press the install icon at the right end of the address bar, or open the ⋮ menu, then **Cast, save, and share**, then **Install page as app**. Press **Install**.

### Use it

- It opens on the [areas dashboard](areas-dashboard.md), or on sign-in when you are signed out. An iPhone keeps the app's sign-in apart from Safari's, so expect to sign in once more in the app. You then stay signed in until 30 days pass without opening it, as in a browser ([sign-in.md](sign-in.md)).
- Sign-in goes to Google and is meant to come back into the app, signed in. **This is not proved yet:** it needs a real iPhone (see "Check it on a phone").
- The app has no Back button. Every page can be left with Medi's own links (checked by reading each page under `apps/web/app/`):
  - The areas, areas table, forecast, search, invites, benchmark and "not found" pages have the logo, which opens Areas, and the Forecast and Areas links.
  - `/welcome` has the logo and a sign-in link.
  - Sign-in leads on to Areas or the page you came from. Already signed in, it also shows the logo and the page links.
- Links to other sites, such as an avalanche center, are outside the app. The phone or browser opens them in its own view, with a way back.
- The app has no reload button. The Areas and forecast pages have a Refresh button instead, and load their data again when you open the app and it is more than 15 minutes old ([refresh-page-data.md](refresh-page-data.md)).
- It needs a connection. There are no offline pages or notifications.

To remove it, delete the icon as for any app.

### Check it on a phone

1. Install Medi on an iPhone with a notch, from the prod site, and open it from its icon. No browser bars show, and the icon is the white bars and M on black.
2. Press "Sign in with Google" and finish. You should land on Areas inside the app, with no browser bars.
3. The clock and notch don't cover Medi's logo, and the home bar doesn't cover the Forecast and Areas links. Turn the phone sideways and look again.
4. Open a forecast, scroll down and move the snow stake. Go to the home screen for 20 minutes, then open Medi again. The time under the heading changes to now, and the page and the stake stay where they were.

## Architecture

All in `apps/web`. No API change and no new package.

- **Manifest:** `app/manifest.ts`, served at `/manifest.webmanifest`. Its `id` is `/` and must never change, or browsers treat it as a second app. `scope` is `/`, so Google's return address, `/sign-in/callback`, is inside the app. The colours are the light ground colour, `GROUND` in `lib/theme.ts`; a manifest takes one colour, not one per theme.
- **Icons:** `app/brand/app-icon.tsx` draws them from the logo's paths with `ImageResponse` (`next/og`). Next.js builds the PNGs once, at build time.

  | Address                       | Size   | For                                                                    |
  | ----------------------------- | ------ | ---------------------------------------------------------------------- |
  | `/apple-icon`                 | 180 px | iPhone home screen; black to the edges, since the phone rounds them    |
  | `/app-icons/icon-192.png`     | 192 px | Android and desktop; rounded tile                                      |
  | `/app-icons/icon-512.png`     | 512 px | Android's opening screen and install window; rounded tile              |
  | `/app-icons/maskable-512.png` | 512 px | Android shapes such as a circle: a smaller mark, inside the middle 80% |

- **Open without a session:** browsers fetch the manifest and icons without the cookie, so those five addresses are in `OPEN_PATHS` (`app/sign-in/session.ts`). See [the security notes](../security/install-as-app.md).
- **Notch and home bar:** the root layout sets `viewport-fit=cover`, and `globals.css` adds `env(safe-area-inset-*)`. The body's padding clears the top and sides on every page. The phone's bottom navigation and the add-place sheet add the bottom inset. The forecast's pinned date and time row stops below the top inset. On a screen without a notch the insets are 0.
- **Clock and battery line:** `theme-color` follows the system's light or dark setting, not Medi's own Light and Dark switch, so with the two set differently that line keeps the system's colour. The iPhone style is `default`, because the see-through style always writes in white, which can't be read on a white page.
- Tests: `app/manifest.test.ts` (the manifest, its colours against the tokens, each PNG's size), `proxy.test.ts` (what answers without a session), `app/shell/shell.test.tsx` (the insets).
