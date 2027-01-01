# Avalanche Canada public reports

A Canadian forecast page lists what backcountry users reported nearby in the last 7 days, from Avalanche Canada's Mountain Information Network (MEDI-77). These are reports from the public, not from Avalanche Canada's forecasters.

## Product

- The reports show in the "Field reports" list of ["Recent reports nearby"](avalanche-activity.md) (MEDI-764), once each, beside any other source's.
- The list says the words are the observers' own, not an avalanche center's forecasts, and the block credits and links https://avalanche.ca/min. There is no link to a single report: its public address isn't known.
- Each report shows its date, its distance in miles, its title, the region and activities, "Avalanche seen" when there was one (with each avalanche's size, problem, aspect, elevation band and trigger in words), signs of instability in plain words ("Whumpfing", "Shooting cracks"), and the comments with their line breaks, the first lines with "Show more".
- The activities, every sign but cracking and collapsing, and each avalanche's details come from this route, which has the newest 20 of the last 7 days. Other reports in the list show what [the activity route](avalanche-activity.md) has.
- When this route fails, the list stays, and a line says some details are missing. When the activity route fails, these reports still list.
- Titles and comments are strangers' text: they show as plain text, never as HTML, and long words break so nothing scrolls sideways at 360 px. No danger colours here.
- Photos, the number of people caught and incident details are not shown.

## Architecture

- The reports come from Medi's stored avalanche reports ([avalanche activity](avalanche-activity.md)), which are collected from `GET https://api.avalanche.ca/min/submissions` when a read finds them more than 30 minutes old. The similar `/min/en/submissions` path answered with nothing, so it isn't used.
- `apps/api/internal/avalanche/reports.go` is the `ReportsService`, over the port `ReportLog`. It reads only for points whose offline time zone is Canadian; any other point, or a failed lookup, gets an empty list. It keeps Avalanche Canada's reports within 50 km and dated in the last 7 days, newest first, at most 20, with the total found, in Avalanche Canada's own codes. When Avalanche Canada fails, the stored reports are served for up to 24 hours after the last collection.
- `GET /avalanche/reports?latitude=&longitude=` (signed in) answers `{reports, total, source}`. Each report has `id`, `date`, `distanceMiles`, `title`, `region`, `activities`, `sawAvalanche`, `instability`, `comments` and `avalanches` (`size`, `aspect`, `elevation`, `trigger`, `problem`, in Avalanche Canada's codes). 400 for bad coordinates; 502 `source_failed` when Avalanche Canada could not be read in the last 24 hours, or Firestore fails.
- `apps/web`: `app/forecast/avalanche-reports.ts` (domain: when to ask, plain words for the codes, what the section shows), `lib/medi-api-client.ts` (`getPublicReports`, which checks every field's type and length), `app/forecast/recent-avalanches.ts` (the merge into the list) and `recent-avalanches-view.tsx`.
- Use of the source: Andy approved Avalanche Canada on 2026-12-26. Its data sharing policy (https://avalanche.ca/data-sharing-policy) lists this network as "coming soon" with no terms of its own; the general rule is to credit Avalanche Canada with a link to avalanche.ca, which the block does.
- Decisions: [ADR-0065](../architecture/adr/0065-avalanche-canada-public-reports.md), [ADR-0287](../architecture/adr/0287-stored-avalanche-reports.md) for the store, and [ADR-0361](../architecture/adr/0361-public-reports-stream-with-the-nearby-block.md) for their place on the page. Security: [Avalanche Canada public reports](../security/avalanche-canada-reports.md).
