# Install Medi as an app

A person can put Medi on a phone's home screen or a computer's app list and open it from its own icon, full screen, with no browser bars (MEDI-580, [ADR-0212](../architecture/adr/0212-install-as-app.md)). It is the same web site with the same sign-in, not a separate app from a store.

One in, one out: nothing is replaced. The install note and footer entry (MEDI-648) add no screen, navigation link, setting or API endpoint, and nothing in Medi told a person how to install before them. Dismissing the note keeps one mark in the browser.

## Product

### The install note

Signed in, on a phone browser, the Areas page shows a short note with the steps for that phone, under the "Areas" heading and its "Updated" line. It shows only on a touch screen 700 px wide or narrower, and never inside the installed app.

| Phone and browser                         | What the note says                                                        |
| ----------------------------------------- | ------------------------------------------------------------------------- |
| iPhone or iPad, Safari                    | "Press Share, then Add to Home Screen", with the Share icon               |
| iPhone, Chrome, Firefox or another        | "Use your browser's Share menu, then Add to Home Screen."                 |
| Android Chrome and others with a prompt   | An **Install Medi** button that opens the browser's own install window    |
| Any other phone, or no prompt offered yet | "Open your browser's menu, then press Install app or Add to Home screen." |

- **Dismiss** hides the note on that device for good.
- **Install Medi on this phone**, in the footer by the Light and Dark switch, opens the same steps at any time, dismissed or not. On an iPhone or iPad the [Alerts page](notifications-page.md) has the steps too, because only the installed app gets [notifications](phone-notifications.md) there.
- Say no to the browser's install window and the button gives way to the words until the browser offers again.
- After an install from the browser, the note and the entry go. A later visit in the browser can show the note again, because a browser doesn't say that Medi is already installed; Dismiss ends that. An iPhone never says it installed anything, so in Safari the note stays until dismissed.
- An iPad is wider than 700 px in most layouts, so it usually shows neither.

### Install it

Open <https://medi.andybernhagen.com> first. Signed out, it shows the [marketing page](welcome-page.md). You can install from there or from the sign-in page, before you sign in. Menu names vary a little between browser versions.

- **iPhone (Safari):** press Share, then **Add to Home Screen**. If there is an "Open as Web App" switch, leave it on. Press **Add**.
- **Android (Chrome):** open the ⋮ menu, press **Add to Home screen** or **Install app**, then **Install**.
- **Desktop (Chrome):** press the install icon at the right end of the address bar, or open the ⋮ menu, then **Cast, save, and share**, then **Install page as app**. Press **Install**.

### Use it

- It opens on the [areas dashboard](areas-dashboard.md), or on sign-in when you are signed out. An iPhone keeps the app's sign-in apart from Safari's, so expect to sign in once more in the app. You then stay signed in until 30 days pass without opening it, as in a browser ([sign-in.md](sign-in.md)).
- Sign-in goes to Google and is meant to come back into the app, signed in. **This is not proved yet:** it needs a real iPhone (see "Check it on a phone").
- The app has no Back button. Every page can be left with Medi's own links (checked by reading each page under `apps/web/app/`):
  - The areas, areas table, forecast, search, alerts, invites, benchmark and "not found" pages have the logo, which opens Areas, and the Forecast, Areas and Alerts links.
  - `/welcome` has the logo and a sign-in link.
  - Sign-in leads on to Areas or the page you came from. Already signed in, it also shows the logo and the page links.
- Links to other sites, such as an avalanche center, are outside the app. The phone or browser opens them in its own view, with a way back.
- The app has no reload button. The Areas and forecast pages have a Refresh button instead, and load their data again when you open the app and it is more than 15 minutes old ([refresh-page-data.md](refresh-page-data.md)).
- It can get [notifications](phone-notifications.md).

### With no signal

The installed app keeps the last Areas page and the last forecast you loaded for each saved area, and shows them when there is no connection, or when Medi takes more than 5 seconds to answer (MEDI-651). One in, one out: they replace the phone's own error page.

- A banner under the header says how old the page is: "No connection. Showing the forecast loaded Tue 6:55 PM.", in the phone's time zone, with the date too after 6 days. When Medi was only slow it starts "Slow connection."
- Once the avalanche forecast's valid time has passed, its danger ratings, colours, problems and warnings go, and the page says "No new avalanche forecast since …". The AI summary and its suggestions go too.
- A page opened on a later day, with the forecast still valid, doesn't call an old rating "today": the Areas table moves tomorrow's rating to today, the forecast page heads each rating with its date only, and the map shows no danger. The danger beside the Avalanche link and the AI summary go.
- One page is kept for each area: the last view opened with a full page load. Another view of that area leads to the kept one. A refresh in place, or moving between a forecast's views, doesn't renew it; opening the area from Areas does.
- With no connection, a page that wasn't loaded before says so, with links to try again and to Areas. When Medi is only slow, the phone keeps waiting for it.
- Not kept: map tiles, places that aren't saved, and every other page. The first page opened after installing isn't kept either.
- Signing out deletes every kept page, and so does another account signing in. Deleting an area deletes its forecast the next time Areas loads.

To remove it, delete the icon as for any app.

### Check it on a phone

1. Install Medi on an iPhone with a notch, from the prod site, and open it from its icon. No browser bars show, and the icon is the white bars and M on black.
2. Press "Sign in with Google" and finish. You should land on Areas inside the app, with no browser bars.
3. The clock and notch don't cover Medi's logo, and the home bar doesn't cover the Forecast, Areas and Alerts links. Turn the phone sideways and look again.
4. In the iPhone's Safari, signed in, open Areas. The note shows the Share steps under the "Updated" line, with no sideways scrolling in light or dark. Inside the installed app, neither the note nor the footer entry shows.
5. On an Android phone, signed in to the site in Chrome with Medi not installed, open Areas. Press **Install Medi**: Chrome's install window opens. Cancel it, and the button gives way to the menu words. Reload, install, and the note goes.
6. In either browser, press **Dismiss**, reload, and check the note stays away and **Install Medi on this phone** is in the footer.
7. Open Areas twice and a saved forecast, then turn on airplane mode. Close the app and open it again: both pages show, with the banner. Turn airplane mode off and sign out, then turn it on: neither shows.
8. Open a forecast, scroll down and move the snow stake. Go to the home screen for 20 minutes, then open Medi again. The time under the heading changes to now, and the page and the stake stay where they were.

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
- **Install note and footer entry** (MEDI-648, `app/shell/`): `install.ts` decides, with no React or browser access, whether to show each and which steps to give; `use-install.ts` reads the browser; `install-note.tsx`, `install-entry.tsx` and `install.css` draw. The server renders neither, so they appear once the page's scripts run.
- **Android's prompt:** Chrome can offer it (`beforeinstallprompt`) before React loads, so a short script in `<head>`, carrying the request's nonce like the theme script, keeps the offer on `window.mediInstall`. It stops Chrome's own install banner only where Medi has a button instead: on a phone, signed in, and not on `/welcome`, which hides the footer. Elsewhere Chrome can offer its banner as before.
- **What is kept:** a dismissal is `medi-install-dismissed` in localStorage. With storage blocked it lasts until the page is reloaded.
- **Notch and home bar:** the root layout sets `viewport-fit=cover`, and `globals.css` adds `env(safe-area-inset-*)`. The body's padding clears the top and sides on every page. The phone's bottom navigation and the add-place sheet add the bottom inset. The forecast's pinned date and time row stops below the top inset. On a screen without a notch the insets are 0.
- **Clock and battery line:** `theme-color` follows the system's light or dark setting, not Medi's own Light and Dark switch, so with the two set differently that line keeps the system's colour. The iPhone style is `default`, because the see-through style always writes in white, which can't be read on a white page.
- Tests: `app/shell/install.test.ts` (which steps for which phone, and the head script), `app/shell/install-view.test.tsx` (the note and entry, dismissing, the prompt), `app/page.test.tsx` (the layout passes the footer entry only when signed in), `app/manifest.test.ts` (the manifest, its colours against the tokens, each PNG's size), `proxy.test.ts` (what answers without a session), `app/shell/shell.test.tsx` (the insets).
