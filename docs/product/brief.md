# Project brief — medi

The product and domain context agents read (ADR-0053: Project brief). Written by the onboarding interview (`platform/procedures/onboard.md`); change it through a PR.

## Idea

Medi is a personal weather and avalanche forecasting tool. Version one is a daily email plus a Next.js web portal. For a point or area it brings together multi-model and ensemble weather forecasts, the avalanche forecast, recent avalanche observations, the NOAA forecast discussion, an AI summary and suggested areas to ride or avoid.

Before a tour, Andy checks Open-Meteo model runs, NWS forecasts and discussions, avalanche-center forecasts and observations, and SNOTEL stations by hand. Pulling all of that together for his home area or an upcoming trip takes time every day.

## Users and business

- **Users:** Andy first, then about 10 invited friends (somewhere between 5 and 15), all backcountry skiers and riders. Each person may save several areas. The wider ski community may come later.
- **Business:** None in v1: personal use, shared with friends by invite only. Andy may try to monetize later in the ski community, after v1.

## Vision

A mountain weather app to give daily information in email/web for snow and avy forecast across various models and data sources.

## Goals and non-goals

Goals, in priority order:

1. Weather forecast for a point, hourly and daily, comparing several models (GFS, ECMWF, GEM and others) with probabilities
2. Avalanche forecast for the area (CAIC first)
3. Recent/historical avalanche activity and observations nearby
4. NOAA/NWS area forecast discussion for the region
5. AI summary of conditions for each saved area
6. Suggested areas, aspects and runs to ride or avoid, based on weather and avalanche forecast, labeled as suggestions
7. Daily email (likely one digest) for saved areas, sent once the avalanche forecast is out, waiting up to a cutoff
8. Next.js web portal with invite-only Firebase/Google sign-in for about 10 friends
9. Deep links to the original sources (NWS, avalanche centers, NOHRSC, CAIC)

Non-goals:

- Future:
- Mobile
- Offline use
- Satellite messaging
- Overlaying avalanche reports on trip-planning maps (or onx/caltopo extensions)
- Monetization
- Paid Google Workspace for sending email

## Architectural expectations

- **Stack:** Next.js web portal plus a daily email job, Claude AI summaries. Auth with Firebase
- **Cloud:** GCP, with every resource managed in Terraform.
- **Environments:** A single prod GCP project for now, the same setup as andy-intelligence.
- **Constraints:** GCP budget of about $10 a month for the prod project, set in Terraform. Claude spend capped at about $5 a month, covering summaries for about 10 users, each with several areas. Email must stay on a free tier (no paid Workspace). While Medi is invite-only it stays on the free, non-commercial Open-Meteo tier: up to 10,000 calls a day, attribution required. Avalanche data must keep the center's intent and follow its publish and expiry times (avalanche.org API). NWS requires a User-Agent header. Treat the repo as public.
- **Quality bar:** Andy wants the experience and presentation to be best in class, clean and usable.
- **Design:** Clean, usable and best in class. Inspiration: Dribbble mountain and snow weather app shots, the Overmorrow app (Material 3, minimal) and Andy's v0 'Medi snow app' prototype. Forecast ideas come from Apple Weather, OpenSnow, NWS, SpotWX and NOHRSC. A design milestone will research these links in depth and customize design.md.

## Open questions

- How long should the email wait for a late avalanche forecast before sending without it? To be tuned by testing.
- How should ride/avoid suggestions be labeled so they read as suggestions, not safety guidance, and keep the center forecast's intent?
- Which ensemble models join the deterministic set from Andy's sample requests, given the Open-Meteo call budget?
- After CAIC, Bridger-Teton and Avalanche Canada (Rogers Pass), which other Mountain West centers come next and in what order?
