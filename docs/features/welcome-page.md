# Welcome page

`/welcome` is a marketing page: it shows what Medi does to someone without an account (MEDI-591). Andy asked on 2026-12-30 for "a marketing page that is publicly available for this system and all its features". It is the only public page: anyone can open it, and search engines may list it (MEDI-592, [ADR-0243](../architecture/adr/0243-public-marketing-page.md)).

One in, one out: it adds a screen because nothing in Medi explains the product to someone without an account. No existing screen covers that, so none goes. Signed out, Medi's address (`/`) opens it.

## Product

Every visitor, signed in or not, sees these parts, top to bottom.

1. **Top bar:** the wordmark, which opens the Areas page (signed out, this page again), and "Sign in". No search, page links or theme switch. The page still follows the saved or system theme.
2. **Opening:** the heading, two sentences, a "Sign in" button and "Invite only, for the US and Canada."
3. **Sample chart**, on the snow field: seven days of snow totals for an invented place, one line per model for six of Medi's eight. A slider labelled "Day and hour", or a drag on the chart, moves the stake in 6-hour steps. The hour, the range and all six values change with it. It starts at Tuesday 6 AM: 11–22″. Without JavaScript it stays there.
4. **Avalanche:** what Medi does with the center's forecast, beside a sample rating and AI summary for Larkspur Pass.
5. **Areas:** a sample table of four areas. On a phone it scrolls sideways inside its own box; the page never does.
6. **Email:** when the daily email goes out, beside a sample one with the same four areas.
7. **Also on every forecast:** six short items.
8. **Limits and sources:** Medi doesn't replace the avalanche center, and where the data comes from.
9. **Footer:** the wordmark, "Medi is invite only." and "Sign in".

## Content rules

Anyone who changes this page keeps to these:

- Never name or quote CAIC, its Regional Discussion, or Chris Tomer. Never quote a real avalanche center's text. No provider or agency logos.
- No real person, email address, saved area or invited account. Use the invented places: Larkspur Pass, Cinder Bowl, North Fork and Teller Creek.
- Mark every part that shows sample data as a sample.
- Describe only what is live. Today that leaves out a phone app, push notifications and forecast accuracy scores. Metric units are live (MEDI-901), but the page says nothing of them yet, and its own sample numbers are in inches.
- No prices, ads, sign-up form or testimonials. Medi uses Open-Meteo's non-commercial tier.
- Follow `design.md`: Sofia Sans, colour tokens only, no cards or shadows, danger colours only on ratings and always with the number and word, 14 px minimum, works from 360 px.
- Load nothing: no call to the Medi API, a weather or avalanche provider, or a map tile host.
- It is public. Put nothing on it that only invited people should see.

## Architecture

All of it is in `apps/web/app/welcome/`:

- `page.tsx`: the page, a server component with the copy. It reuses the forecast page's danger block and the shared wordmark and length formatter (`lib/units.ts`).
- `sample-chart.tsx`: the chart and its slider, the only part that runs in the browser. The server draws it first at Tuesday 6 AM. It reuses the forecast's line paths, line samples, pointer handling and slider style.
- `sample.ts`: the invented areas and model totals, and `readingAt`, which gives the hour, range and model values at a step. No React.
- `welcome.css`: the page's styles, apart from `globals.css`. It also hides the [app shell](app-shell.md)'s top bar and footer, so only the page's own show.

**Search engines:** `page.tsx` overrides the root layout's `noindex` with `index, follow`, and names a title, a description, Open Graph text and, when `MEDI_PUBLIC_URL` is set, the canonical address. `app/robots.ts` serves `/robots.txt`, which blocks nothing.

**Security:** public, with no cookie passed to it, no input and no real data ([security notes](../security/public-marketing-page.md)).

**Tests:** `sample.test.ts` checks the numbers. `page.test.tsx` checks the copy and its order, the sample marks, that "CAIC" and "Tomer" don't appear, that rendering and mounting the page requests nothing, that the slider moves everything together, the search tags, and that no other page lifts `noindex`. `proxy.test.ts` checks that only this page opens, gets no cookie and causes no outside call.

To look at it, run `pnpm --filter web dev` and open `http://localhost:3000/welcome` at 360 px and 1280 px wide in both themes.
