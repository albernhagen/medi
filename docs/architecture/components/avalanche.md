# Avalanche

The avalanche services in `apps/api` and what the forecast page shows from them.

## Forecast

The API's `GET /avalanche/forecast` returns the avalanche forecast for a point from avalanche.org, with cleaned text, server-side expiry and an in-memory cache ([ADR-0046](../adr/0046-avalanche-forecast-route.md), [feature](../../features/avalanche-forecast.md)).

For a point in a Canadian time zone, the avalanche service also asks Avalanche Canada, a second adapter behind its own port, and uses the forecast of the point's country ([ADR-0064](../adr/0064-avalanche-canada-second-avalanche-source.md), [feature](../../features/avalanche-canada.md)).

For a US or Canadian point, `/forecast` calls `GET /avalanche/forecast` together with the weather forecast, shows it also when the weather failed, and streams today's highest danger into the sub nav, the danger block into the Overview and Avalanche views and the center's words into Avalanche; the web server parses the center's HTML itself into React elements ([feature](../../features/avalanche-forecast-page.md)).

## Public reports

The avalanche log (`internal/avalanchelog`) keeps what the public reported in Firestore, in one form for every source, without the posters' names. Its sources are Avalanche Canada's Mountain Information Network and, for CAIC's readers only, the avalanches and field reports sent to CAIC. A read that finds Avalanche Canada's last collection more than 30 minutes old collects its last 7 days again, plus two older months until 2016 is reached. For a point in or near Colorado, CAIC's two feeds are read the same way, by page, in one collection ([ADR-0357](../adr/0357-caic-field-reports-beside-its-avalanches.md)). Collecting doesn't know who CAIC's readers are: the route checks the account and passes the answer down to the store's query, which leaves CAIC out by default ([ADR-0327](../adr/0327-caic-avalanches-stored-for-its-readers.md)). `GET /avalanche/activity` answers from it with the reports within 50 km and 7 or 30 days, their signs of instability, a summary and each source's status ([ADR-0287](../adr/0287-stored-avalanche-reports.md), [feature](../../features/avalanche-activity.md)).

`/forecast` asks for it in the Avalanche view, together with the weather forecast, and streams it into "Recent reports nearby": the avalanches, with how many match the forecast's best-matching problem, and the field reports. In Canada the same block adds what `GET /avalanche/reports` says of each public report. A press on 30 days asks again through a server action, for that block alone.

`GET /avalanche/map` answers from the same log with the avalanches in a map box for any range of days, grouped when more than 500 match. It reads one prepared list per source and season, which the store updates with every save, so a request costs at most 536 Firestore reads. With `include=reports` the answer has the field reports too, for at most 1,537 reads ([ADR-0970](../adr/0970-field-reports-in-the-maps-season-lists.md)); the area page's [Maps view](../../features/area-maps.md#field-reports) asks for them. The Areas map's [Avalanches layer](../../features/areas-map.md) reads it through the web server ([ADR-0338](../adr/0338-avalanche-map-from-season-lists.md)).

`GET /avalanche/reports` reads the same log: for a Canadian point only, the reports within 50 km and 7 days in Avalanche Canada's own codes, which `/forecast` merges into the field reports of "Recent reports nearby" ([ADR-0065](../adr/0065-avalanche-canada-public-reports.md), [ADR-0361](../adr/0361-public-reports-stream-with-the-nearby-block.md), [feature](../../features/avalanche-canada-reports.md)).

## Zones for the map

`GET /avalanche/zones` returns every US zone's outline with today's danger as GeoJSON, for the Areas map: a zones service in `internal/avalanche` keeps one shared copy of avalanche.org's map layer, simplified to about 150 KB, refreshed at most every 30 minutes and served marked stale for up to 24 hours when avalanche.org fails ([feature](../../features/avalanche-zones.md)).

## History

`GET /history` returns what Medi stored about a point for each day of a range: the avalanche forecast, the weather models' forecast, the snow station's readings and whether an AI summary was kept. `internal/history` joins them through its own ports, over the Firestore adapters of the jobs that wrote them. The digest job stores each morning's zone outlines, so the route finds the point's zone for each day without calling a center ([ADR-0290](../adr/0290-area-history-route.md), [feature](../../features/area-history.md)).

The same job fills in the avalanche forecasts back to October 1, 2026, a few on each run: Canada's ([ADR-0286](../adr/0286-canadian-avalanche-backfill.md), [feature](../../features/canadian-avalanche-backfill.md)) and each US center's ([ADR-0320](../adr/0320-avalanche-history-backfill.md), [feature](../../features/avalanche-history-backfill.md)).

## CAIC Regional Discussion

`GET /avalanche/discussion` serves CAIC's Regional Discussion through its own adapter (`internal/providers/caic`) and service: only the accounts `MEDI_CAIC_OWNEREMAIL` names and those the owner turned on at `/admin` (at most 3 in all, which `internal/invites` decides) get the text, read from CAIC's own JSON after robots.txt and cached once for all of Colorado; everyone else gets a link, with no call to CAIC. `/forecast` streams it under a CAIC forecast's text ([ADR-0068](../adr/0068-caic-regional-discussion-for-one-account.md), [ADR-0144](../adr/0144-caic-regional-discussion-for-named-accounts.md), [ADR-0239](../adr/0239-the-owner-picks-caic-readers-on-the-admin-page.md), [feature](../../features/caic-regional-discussion.md)).

Each time the service fetches the text, it also saves one copy per region and issue date in Firestore, behind the port `DiscussionStore` (adapter `internal/avalanche/firestorediscussions`). A failed or slow save never stops the live answer. The API reads a copy only after the same account check, and no route does yet ([ADR-0257](../adr/0257-keep-caic-regional-discussions.md)).

## Claude's tools

Claude reads the same services through four tools on `/mcp`: forecasts for up to 10 places, danger by zone, avalanches near a place and CAIC's Regional Discussion. Who gets CAIC's text and records is the same account check as on the routes ([ADR-0345](../adr/0345-avalanche-tools-for-claude.md), [feature](../../features/claude-avalanche-tools.md)).
