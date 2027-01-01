---
title: The digest sends HTML with a plain-text part, and reads forecasts and stored summaries without calling Claude
status: proposed; its per-run, in-memory Open-Meteo cap superseded by ADR-0103, and its rule that the digest never calls Claude superseded by ADR-0313, and its inline-styles-only rule superseded by ADR-0767
date: 2026-12-27
---

# ADR-0094: The digest sends HTML with a plain-text part, and reads forecasts and stored summaries without calling Claude

## Context

ADR-0081 made the daily email a plain-text list of saved areas with a 64 KB body cap. MEDI-174 makes it the email Andy reads each morning on his phone: for each area, the avalanche danger and key messages, then the AI summary, then key weather. That needs layout (design.md's colours and type), the forecast sources the API already uses, and the summaries the API stores once per share key (ADR-0084).

## Decision

- **Two parts with the same content.** `digest.Compose` renders one view model through two templates: `html/template` for a `text/html` part and `text/template` for a `text/plain` part. `smtpmail` sends them as `multipart/alternative`, plain text first, each quoted-printable UTF-8. This supersedes ADR-0081's plain-text-only email.
- **Order inside each area: danger and key messages, summary, weather.** Email clients clip long messages, so the content that matters most comes first. Key messages are cut at 1,200 characters, with a line saying the center's message continues on its page and a link to it.
- **Inline styles, fluid width.** Many email clients drop style sheets, so styles are inline. No element has a fixed width over 375 px; the content column only has a `max-width`.
- **A new port, `digest.Conditions`.** The domain still imports no other Medi package. `cmd/digest` adapts `summary.Builder` (the weather, avalanche and location services, built as the API builds them) and the summary `Store` to it. It builds each point once per run.
- **Summaries are read, never written.** `summary.Latest` returns the stored summary for a bundle only when its avalanche forecast is still the bundle's and current, and it is under 24 hours old. It never calls the `Summarizer`, so the digest spends nothing on Claude. A missing or unreadable summary leaves the section out and never blocks the email.
- **A failed forecast doesn't block the email either.** That area shows one sentence instead.
- **Forecasts are read after the claim** (ADR-0090), so the runs every 15 minutes ask no source for people who already have today's email. A run stopped while it reads them releases the claim and sends nothing.
- **Each run has small limits of its own.** The Open-Meteo count is in memory, so a digest run can't see what the API spent (ADR-0048). A run may spend at most 1,500 weighted calls and read at most 60 distinct points; with the API's 8,000 a day that stays under Open-Meteo's free 10,000 when one run sends the day's digests. An area past the limit goes out with one sentence. A point is read once a run, also when it failed, so a slow source is not asked again for each person.
- **Run timeout 9 minutes**, up from 5, for the forecast calls. The prod job stops at 10.
- **Body cap 192 KB.** The cap covers both parts together. The largest digest, 25 areas with every text at its cap, is about 170 KB. The 64 KB cap of ADR-0081 is superseded.

## Consequences

- The command now needs the API's settings (`MEDI_APP_USERAGENT`, and `MEDI_APP_ENVIRONMENT=local` because it uses the emulators) and makes live calls to the weather, avalanche and location sources.
- Until something stores summaries (MEDI-7), every area goes without a summary section.
- A digest with many areas can still pass Gmail's 102 KB clip. The danger and key messages of the first areas always show.
- The email is light only (`color-scheme: light`); a dark version is left for later.
