# Avalanche Canada public reports

A Canadian forecast page lists what backcountry users reported nearby in the last 7 days, from Avalanche Canada's Mountain Information Network (MEDI-77). These are reports from the public, not from Avalanche Canada's forecasters.

## Product

- A "Public reports nearby" section sits under the avalanche forecast, inside "Read the full forecast" (MEDI-290), only on a page whose point is in Canada. It shows once the avalanche forecast has answered, with its own loading line until the reports come; when the avalanche forecast has no text to show (no zone, a failed call), it shows on its own. On its own it is headed one level higher (an h2, with each report an h3), so the page's outline never jumps a level; inside the center's text it is an h3 with h4 reports.
- It says the reports come from the public, not from Avalanche Canada's forecasters, and credits and links https://avalanche.ca/min. There is no link to a single report: its public address isn't known.
- Each report shows its date, its distance in miles, its title, the region and activities, "Avalanche seen" when there was one (with each avalanche's size, problem, aspect, elevation band and trigger in words), signs of instability in plain words ("Whumpfing", "Shooting cracks"), and the full comments with their line breaks.
- The 5 newest show first. The rest, up to 20 in all, sit behind a "Show all" control that works without JavaScript. When more than 20 were found, a line says so and links avalanche.ca.
- With no reports nearby, the section says so. When the reports fail to load, only this section says so, with a link to avalanche.ca/min; the forecast still shows.
- Titles and comments are strangers' text: they show as plain text, never as HTML, and long words break so nothing scrolls sideways at 360 px. No danger colours here.
- Photos, the number of people caught and incident details are left out.

## Architecture

- `apps/api/internal/providers/avcan` adds `GetSubmissions`: `GET https://api.avalanche.ca/min/submissions?fromdate=YYYY-MM-DD`, with no key, the client's 15-second timeout and an 8 MB body cap (7 days for all of Canada was 270 KB on 2026-12-26). The similar `/min/en/submissions` path answered with nothing, so it isn't used. The item struct has no fields for `userID` and `username`, so they are dropped as the answer is decoded. One item that doesn't decode is skipped.
- `apps/api/internal/avalanche/reports.go` is the `ReportsService` with its own port, `CanadaReportsProvider`. It asks only for points whose offline time zone is Canadian; any other point, or a failed lookup, gets an empty list with no call. One answer covers all of Canada, so the decoded list is cached once for 30 minutes (a failure for 1 minute), and simultaneous requests share one fetch. Each point filters that list: within 50 km and dated in the last 7 days, newest first, at most 20, with the total found. A report dated after today (a stranger types the day) counts on the day it was posted, or is left out.
- `GET /avalanche/reports?latitude=&longitude=` (signed in) answers `{reports, total, source}`. Each report has `id`, `date`, `distanceMiles`, `title`, `region`, `activities`, `sawAvalanche`, `instability`, `comments` and `avalanches` (`size`, `aspect`, `elevation`, `trigger`, `problem`, in Avalanche Canada's codes). 400 for bad coordinates; 502 `source_failed` when Avalanche Canada fails.
- `apps/web`: `app/forecast/avalanche-reports.ts` (domain: when to ask, plain words for the codes, what the section shows), `lib/medi-api-client.ts` (`getPublicReports`, which checks every field's type and length) and `app/forecast/reports.tsx` (the streamed section).
- Use of the source: Andy approved Avalanche Canada on 2026-12-26. Its data sharing policy (https://avalanche.ca/data-sharing-policy) lists this network as "coming soon" with no terms of its own; the general rule is to credit Avalanche Canada with a link to avalanche.ca, which the section does.
- Decision: [ADR-0065](../architecture/adr/0065-avalanche-canada-public-reports.md). Security: [Avalanche Canada public reports](../security/avalanche-canada-reports.md).
