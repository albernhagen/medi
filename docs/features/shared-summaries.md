# Shared summaries

Every area with the same forecast point, time zone and avalanche zone (the bundle's share key) gets the same AI summary, stored once in Firestore. Medi calls Claude only when no usable summary is stored. Decision: [ADR-0084](../architecture/adr/0084-shared-summaries-by-share-key.md). The minimum age and share key below: [ADR-0117](../architecture/adr/0117-avoid-list-in-code-and-fewer-summary-calls.md).

## Product

- Two friends with areas in the same zone see the same summary, made at the same time, from one Claude call.
- A stored summary is reused while its inputs are unchanged. When they change, it is still reused until it is 6 hours old or a new day starts in the area's time zone; after that the next request makes a new one.
- When the avalanche forecast behind a stored summary expires or is replaced, the next request makes a new summary, even inside the 6 hours.
- While the avalanche forecast is expired and the center has not published the next one, no summary is shown and Claude is not called.
- After a failed call, no other call is made for that area's share key for 15 minutes.
- The avoid list is never stored with the latest summary: it is built from the center's latest forecast each time.
- The daily email asks for the summary the same way, right before it is sent ([daily digest](daily-digest.md#summaries), [ADR-0313](../architecture/adr/0313-digest-makes-missing-summaries.md)). So an area nobody opened that morning has one, and the page then shows it too.
- When a new summary can't be made (the daily call cap, Claude failed, or its answer failed the check):
  - the last stored summary is shown with the time it was made, if its avalanche forecast is still current;
  - if that forecast expired or was replaced, no summary and no ride or avoid suggestions are shown, only an out-of-date status;
  - with nothing stored, no summary is shown.
- Before a stored summary is shown, its ride suggestions are checked again against today's ratings and problems.
- Medi also keeps one copy of the summary per share key and day, in the area's time zone, for a future history view. A later summary the same day replaces that day's copy. Copies hold the ride and avoid suggestions as shown when the summary was made, and never expire. [`GET /history`](area-history.md) says which days have one; no page shows them yet. Decision: [ADR-0254](../architecture/adr/0254-dated-summaries.md).
- A day has no copy when no new summary was made for that share key: nobody opened the area and no email covered it, or the call failed.

## Statuses

| Status        | Summary shown | Meaning                                                                               |
| ------------- | ------------- | ------------------------------------------------------------------------------------- |
| `new`         | yes           | Made for this request                                                                 |
| `stored`      | yes           | Stored; inputs unchanged or the summary is from today and under 6 hours old           |
| `last`        | yes, its time | A new one could not be made; the stored one's avalanche forecast is still current     |
| `out_of_date` | no            | The avalanche forecast is expired, or it was replaced and a new one could not be made |
| `none`        | no            | Nothing stored and none could be made                                                 |

`Answer.Cause` holds the reason a call failed, such as `summary.ErrLimitReached` for the daily cap.

## Architecture

- `apps/api/internal/summary/store.go`: the `Store` port, `Stored`, `ForecastRef` and `Service`. `Service.Get(ctx, bundle)` reads the store, decides whether to call, holds one lock per share key around the call and stores the result, then its dated copy (`DatedCopy`). `ErrDatedNotStored` means only the copy was refused: the API logs it and the next request reuses the stored summary.
- `apps/api/internal/summary/firestoresummaries`: the Firestore adapter. Each share key is the document `summaries/{shareKey}` with fields `summary` (JSON text), `inputHash`, `madeAt` (timestamp) and `forecast` (JSON text). Each dated copy is the document `summaryDays/{shareKey}_{YYYY-MM-DD}` with fields `summary`, `avoid` (both JSON text), `inputHash` and `madeAt`. The same commit writes `summaryPoints/{point}_{YYYY-MM-DD}`, with the copy's `shareKey`, so a point's days can be listed without its avalanche zones ([ADR-0290](../architecture/adr/0290-area-history-route.md)). A key or date that can't be in a document ID is an error, without a call.
- `apps/api/internal/summary/summarytest`: `Store`, the in-memory fake, and `StoreContract`, the tests every store passes, run on the store alone and under `Service`.
- Tests: `store_test.go` (the contract on the fake, plus service errors), `firestoresummaries_test.go` (the contract on a fake Firestore server, bad documents, bad keys and dates) and `firestoresummaries_integration_test.go` (the contract, and the refusal of a client without admin rights, against the Firestore emulator: `docker compose up -d firebase-emulators`, then `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/summary/firestoresummaries/` from `apps/api`).
