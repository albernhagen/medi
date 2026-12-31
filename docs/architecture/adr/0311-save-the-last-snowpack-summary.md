---
title: Save each point's last snowpack summary for when the live one is late
status: proposed
date: 2026-12-31
---

# ADR-0311: Save each point's last snowpack summary for when the live one is late

Adds to [ADR-0171](0171-snowpack-against-normal.md), whose summaries are kept in memory only. The rest of that ADR stands.

## Context

The Areas page's rows wait at most 4 seconds for the snowpack against normal. A new API process has nothing in memory, so it first downloads the whole SNOTEL station list. On 2026-12-31 that took 3.3 to 5.3 seconds. The API scales to zero and every deploy starts a new process, so the Snowpack column was often blank for areas that have data, in every row at once (MEDI-816). British Columbia's files take about 5 seconds.

## Decision

- **One new Firestore collection,** `snowpackSummaries/{latitude}_{longitude}`, with the last live summary of each saved area's point. The key is the point, not the user or the area, so two users at one place share it.
- **The live summary comes first.** The saved one is used only when the live one isn't in after the 4 seconds or its source failed, and only while its reading is at most 3 days old by the station's calendar. That is the same limit the live rule has, so a saved summary is never older than a live one could be.
- **"No station" is an answer, not a failure.** A saved summary never replaces it.
- **The rule is in the domain** (`SummaryKeeper` in `internal/snowpack`), behind the port `SummaryStore`. It sits above the choice of station, so it covers SNOTEL, British Columbia and Alberta.
- **The API says why there is no snowpack,** in `snowpackStatus`: `no_station` or `failed`.
- **Few calls to Firestore.** The saved summary is read only when the live one takes over a quarter of a second. A summary is saved only when its numbers differ from what this process last saved for the point.
- **The save runs inside the request when there is time left,** for at most 1 second, because Cloud Run gives a process almost no CPU between requests.

## Consequences

- A point's first load ever can still say "Didn't load", because nothing is saved yet.
- A live summary that comes in after the answer has gone may get too little CPU to be saved within its 1 second. The point's next load in the same process finds the summary in memory and saves it inside the request. So a new point can need a second load before it is saved. This has not been measured in production.
- A row can show a reading up to 3 days old for one load. The `date` in the answer is the reading's own.
- About one write a day for each point, plus one for each new process, and one read for each row of a cold start.
- Nothing deletes a point's document when its last area goes. It is under 2 KB and is replaced, not added to. Risk and next step: [R-MEDI-816](../../security/risks/R-MEDI-816.md).

## Options not taken

- Wait longer than 4 seconds: holds the whole row back.
- Save the station list instead: a large list to read and decode on each cold start, for SNOTEL only, and the readings still have to be fetched.
- Keep one API process always running: costs money, and a deploy still starts cold.
- Have the page ask again: a second request for each row, and the dash still shows first.
