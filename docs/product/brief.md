# Project brief — medi

The product and domain context agents read (ADR-0053: Project brief). Written by the onboarding interview (`platform/procedures/onboard.md`); change it through a PR.

## Idea

Medi is a personal weather and avalanche forecasting tool for backcountry skiers and riders. Before a tour, Andy checks Open-Meteo model runs, NWS forecasts and discussions, avalanche-center forecasts and observations, and SNOTEL stations, all by hand. Pulling that together for a home area or an upcoming trip takes time every day. Medi brings it into one place. For a point or a saved area it shows multi-model and ensemble weather forecasts, the avalanche forecast, recent avalanche observations, the forecast discussion, an AI summary and suggestions on where to ride or what to avoid. Version one is a Next.js web portal

Before a tour, Andy checks Open-Meteo model runs, NWS forecasts and discussions, avalanche-center forecasts and observations, and SNOTEL stations by hand. Pulling all of that together for his home area or an upcoming trip takes time every day.

## Users and business

- **Users:** - **Andy first**, then about 10 invited friends (somewhere between 5 and 15), all backcountry skiers and riders. - Each person may save several areas (the API allows at most 25 per user). - **Invite only:** only emails on the invite list can sign in, with Firebase/Google sign-in. Andy manages the list with the `invite` command. - The wider ski community may come later. That is not part of v1. What limits them: - Coverage is US and Canadian points only. A point elsewhere is "not covered". - Avalanche data comes from the centers Medi supports so far: avalanche.org centers
- **Business:** None in v1: personal use, shared with friends by invite only. Andy may try to monetize later in the ski community, after v1.

## Vision

A mountain weather app to give daily information in email/web for snow and avy forecast across various models and data sources.

## Goals and non-goals

**Goals**, in priority order (from the brief):

1. Weather forecast for a point, hourly and daily, comparing several models (GFS, ECMWF, GEM and others) with probabilities.
2. Avalanche forecast for the area (CAIC first).
3. Recent and past avalanche activity and observations nearby.
4. NOAA/NWS area forecast discussion for the region.
5. AI summary of conditions for each saved area.
6. Suggested areas, aspects and runs to ride or avoid, based on the weather and avalanche forecast, labeled as suggestions.
7. A daily email (likely one digest) for saved areas, sent once the avalanche forecast is out, waiting up to a cutoff.
8. A Next.js web portal with invite-only Firebase/Google sign-in for about 10 friends.
9. Links to the original sources (NWS, avalanche centers, NOHRSC, CAIC).

The experience and presentation should be best in class: clean and usable.

**Non-goals** (some may come later):

- Mobile apps
- Offline use
- Satellite messaging
- Overlaying avalanche reports on trip-planning maps, or onX/CalTopo extensions
- Making money from it (Andy may try this after v1)
- Paid Google Workspace for sending email
- Safety guidance: suggestions must never read as safety advice, and must keep the avalanche center's intent

## Architectural expectations

- **Stack:** Next.js web portal plus a daily email job, Claude AI summaries. Auth with Firebase
- **Cloud:** GCP, with every resource managed in Terraform.
- **Environments:** A single prod GCP project for now, the same setup as andy-intelligence.
- **Constraints:** **Budgets and caps** - GCP: about $10 a month for the prod project, set in Terraform, with alerts at 50%, 90% and 100%. The alerts don't stop spending. - Claude: about $5 a month for summaries for about 10 users. The API sends at most `MEDI_ANTHROPIC_DAILYCAP` (40) requests a UTC day, retries included, counted in Firestore. No request goes out when the count can't be read.
- **Quality bar:** Andy wants the experience and presentation to be best in class, clean and usable.
- **Design:** Clean, usable and best in class. Inspiration: Dribbble mountain and snow weather app shots, the Overmorrow app (Material 3, minimal) and Andy's v0 'Medi snow app' prototype. Forecast ideas come from Apple Weather, OpenSnow, NWS, SpotWX and NOHRSC. A design milestone will research these links in depth and customize design.md.

## Open questions

From the brief:

- How long should the daily email wait for a late avalanche forecast before sending without it? To be tuned by testing.
- How should ride/avoid suggestions be labeled so they read as suggestions, not safety guidance, and keep the center forecast's intent?
- After CAIC, Bridger-Teton and Avalanche Canada (Rogers Pass), which other Mountain West avalanche centers come next, and in what order?

The brief also asks which ensemble models to use. That is settled: GFS, ECMWF and GEM (ADR-0052).

Found in the repo:

- Which source covers recent avalanche observations for US points? Today they exist only for Canadian points (Avalanche Canada public reports).
