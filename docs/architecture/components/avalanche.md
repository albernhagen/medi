# Avalanche

The avalanche services in `apps/api` and what the forecast page shows from them.

## Forecast

The API's `GET /avalanche/forecast` returns the avalanche forecast for a point from avalanche.org, with cleaned text, server-side expiry and an in-memory cache ([ADR-0046](../adr/0046-avalanche-forecast-route.md), [feature](../../features/avalanche-forecast.md)).

For a point in a Canadian time zone, the avalanche service also asks Avalanche Canada, a second adapter behind its own port, and uses the forecast of the point's country ([ADR-0064](../adr/0064-avalanche-canada-second-avalanche-source.md), [feature](../../features/avalanche-canada.md)).

For a US or Canadian point, `/forecast` calls `GET /avalanche/forecast` once the forecast is in, or has failed, and streams today's highest danger into the sub nav, the danger block into the Overview and Avalanche views and the center's words into Avalanche; the web server parses the center's HTML itself into React elements ([feature](../../features/avalanche-forecast-page.md)).

## Public reports

`GET /avalanche/reports` is a second call on the same Avalanche Canada adapter, behind its own port and reports service: for a Canadian point only, it takes the public's reports within 50 km and 7 days from the stored avalanche records below (without the posters' names), and `/forecast` streams them into their own section under the avalanche forecast ([ADR-0065](../adr/0065-avalanche-canada-public-reports.md), [feature](../../features/avalanche-canada-reports.md)).

## Stored avalanches and field reports

`internal/avalanchelog` keeps avalanches and field reports in Firestore, in one record whatever the source, and serves `GET /avalanche/activity`, `GET /avalanche/reports` and the AI summary's observations. A read collects a source again when its last collection is over 30 minutes old, one run at a time, and each run also fetches up to two older months back to 2016. Each source is a collector behind a port; Avalanche Canada is the only one so far ([ADR-0271](../adr/0271-stored-avalanche-records.md), [feature](../../features/avalanche-activity.md)).

## Zones for the map

`GET /avalanche/zones` returns every US zone's outline with today's danger as GeoJSON, for the Areas map: a zones service in `internal/avalanche` keeps one shared copy of avalanche.org's map layer, simplified to about 150 KB, refreshed at most every 30 minutes and served marked stale for up to 24 hours when avalanche.org fails ([feature](../../features/avalanche-zones.md)).

## CAIC Regional Discussion

`GET /avalanche/discussion` serves CAIC's Regional Discussion through its own adapter (`internal/providers/caic`) and service: only the accounts `MEDI_CAIC_OWNEREMAIL` names (at most 3) get the text, read from CAIC's own JSON after robots.txt and cached once for all of Colorado; everyone else gets a link, with no call to CAIC. `/forecast` streams it under a CAIC forecast's text ([ADR-0068](../adr/0068-caic-regional-discussion-for-one-account.md), [ADR-0144](../adr/0144-caic-regional-discussion-for-named-accounts.md), [feature](../../features/caic-regional-discussion.md)).
