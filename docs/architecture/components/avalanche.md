# Avalanche

The avalanche services in `apps/api` and what the forecast page shows from them.

## Forecast

The API's `GET /avalanche/forecast` returns the avalanche forecast for a point from avalanche.org, with cleaned text, server-side expiry and an in-memory cache ([ADR-0046](../adr/0046-avalanche-forecast-route.md), [feature](../../features/avalanche-forecast.md)).

For a point in a Canadian time zone, the avalanche service also asks Avalanche Canada, a second adapter behind its own port, and uses the forecast of the point's country ([ADR-0064](../adr/0064-avalanche-canada-second-avalanche-source.md), [feature](../../features/avalanche-canada.md)).

For a US or Canadian point, `/forecast` calls `GET /avalanche/forecast` once the forecast is in, or has failed, and streams today's highest danger into the sub nav, the danger block into the Overview and Avalanche views and the center's words into Avalanche; the web server parses the center's HTML itself into React elements ([feature](../../features/avalanche-forecast-page.md)).

## Public reports

The avalanche log (`internal/avalanchelog`) keeps what the public reported in Firestore, in one form for every source, without the posters' names. The first source is Avalanche Canada's Mountain Information Network. A read that finds the last collection more than 30 minutes old collects the last 7 days again, plus two older months until 2016 is reached. `GET /avalanche/activity` answers from it with the reports within 50 km and 7 or 30 days, a summary and each source's status ([ADR-0287](../adr/0287-stored-avalanche-reports.md), [feature](../../features/avalanche-activity.md)).

CAIC's avalanches are the second source (adapter `avalanchelog/caiclog`). A read of a point near Colorado collects them page by page, whoever asks, when `MEDI_CAIC_COLLECT` is on. The store query leaves them out unless the API says the account is a CAIC reader ([ADR-0318](../adr/0318-caic-avalanches-for-caic-readers.md)).

`GET /avalanche/reports` reads the same log: for a Canadian point only, the reports within 50 km and 7 days in Avalanche Canada's own codes, which `/forecast` streams into their own section under the avalanche forecast ([ADR-0065](../adr/0065-avalanche-canada-public-reports.md), [feature](../../features/avalanche-canada-reports.md)).

## Zones for the map

`GET /avalanche/zones` returns every US zone's outline with today's danger as GeoJSON, for the Areas map: a zones service in `internal/avalanche` keeps one shared copy of avalanche.org's map layer, simplified to about 150 KB, refreshed at most every 30 minutes and served marked stale for up to 24 hours when avalanche.org fails ([feature](../../features/avalanche-zones.md)).

## History

`GET /history` returns what Medi stored about a point for each day of a range: the avalanche forecast, the weather models' forecast, the snow station's readings and whether an AI summary was kept. `internal/history` joins them through its own ports, over the Firestore adapters of the jobs that wrote them. The digest job stores each morning's zone outlines, so the route finds the point's zone for each day without calling a center ([ADR-0290](../adr/0290-area-history-route.md), [feature](../../features/area-history.md)).

## CAIC Regional Discussion

`GET /avalanche/discussion` serves CAIC's Regional Discussion through its own adapter (`internal/providers/caic`) and service: only the accounts `MEDI_CAIC_OWNEREMAIL` names (at most 3) get the text, read from CAIC's own JSON after robots.txt and cached once for all of Colorado; everyone else gets a link, with no call to CAIC. `/forecast` streams it under a CAIC forecast's text ([ADR-0068](../adr/0068-caic-regional-discussion-for-one-account.md), [ADR-0144](../adr/0144-caic-regional-discussion-for-named-accounts.md), [feature](../../features/caic-regional-discussion.md)).

Each time the service fetches the text, it also saves one copy per region and issue date in Firestore, behind the port `DiscussionStore` (adapter `internal/avalanche/firestorediscussions`). A failed or slow save never stops the live answer. The API reads a copy only after the same account check, and no route does yet ([ADR-0257](../adr/0257-keep-caic-regional-discussions.md)).
