# Saved areas

Each user's saved areas, the Areas page and its numbers per area.

## Storage and rules

Each user's saved areas are the Firestore documents `users/{uid}/areas/{areaId}`, served by `GET`, `POST /areas` and `PATCH`, `DELETE /areas/{id}`: the `internal/areas` domain package checks the name, the point (through the cached location service, US and Canada only) and a limit of 25 per user, puts an area on an official place or keeps it the user's own ([ADR-0355](../adr/0355-places-are-official-or-private.md)), and its `Store` port is implemented by `internal/areas/firestoreareas`, which checks the limit in a Firestore transaction.

That adapter calls Firestore through `internal/firestorerest`, a small shared REST client with tokens, caps and transactions; the invite adapter still has its own copy ([ADR-0067](../adr/0067-saved-areas-in-firestore.md), [feature](../../features/saved-areas.md)).

Claude reads a person's areas and can add one through tools on `/mcp`. They use the same domain service and store, and the same glance, with new Open-Meteo calls from Claude's share ([ADR-0376](../adr/0376-claude-can-add-an-area-and-owner-tools-have-their-own-server.md), [feature](../../features/claude-area-tools.md)).

## Areas page and saving

The web server's `/areas` dashboard, the first page after sign-in, lists, renames and deletes the saved areas through server actions, and `/forecast` offers "Save this area" for a point that isn't saved.

Every Save opens one screen (the name, whether the place is official or the user's own with a choice when an official one is within a mile, elevations) whose server actions call `GET /places/nearby`, `GET /location/forecast-point` and `POST /areas` (MEDI-349, MEDI-664, [ADR-0241](../adr/0241-save-on-one-screen.md), [feature](../../features/add-a-place.md)), and then offers the official places within 25 miles from `GET /places/official`, each saved by its own action (MEDI-665, MEDI-846, [ADR-0387](../adr/0387-the-save-screen-says-official-or-custom.md), [ADR-0248](../adr/0248-nearby-places-are-added-one-at-a-time-after-the-save.md)); without JavaScript it saves in one step under the place's name ([ADR-0139](../adr/0139-save-an-area-in-one-step-with-no-coordinate-forms.md)) ([ADR-0070](../adr/0070-areas-dashboard-after-sign-in.md), [feature](../../features/areas-dashboard.md)).

## Numbers per area

Each row of the Areas page's comparison table streams in its snow, wind and avalanche danger from `GET /areas/{id}/glance`, which reads the area and asks the weather and avalanche services at once.

The glance's weather part comes from the today service in `internal/weather`, which reads the point's full forecast: the forecast cache it shares with the weather service, else its own caching client over the forecast saved in Firestore, which calls Open-Meteo only when nothing is saved, from a quarter of the daily budget, for the forecast and the air aloft but not the conditions.

The glance also carries the comparison table's numbers: snow ranges for 24 hours, 3 days and 7 days, each with its average and likely range, a good-snow flag that needs both the forecast and the avalanche danger, a rain or thaw note, the row's danger, the freezing level for today and tomorrow, three days of temperature, sky, wind and freezing level as likely ranges ([ADR-0269](../adr/0269-glance-day-ranges.md)), danger by band for today and tomorrow, the nearest SNOTEL station from the snowpack service, and the snow ranges at each other elevation the area follows, worked out from the same forecast with no Open-Meteo call ([feature](../../features/forecast-elevations.md)) ([ADR-0132](../adr/0132-area-glance-reads-the-saved-forecast.md), [feature](../../features/area-glance.md)).
