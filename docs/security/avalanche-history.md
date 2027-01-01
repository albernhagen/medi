# Security: avalanche history

Covers the step of the `digest` command that saves every zone's avalanche forecast (MEDI-674, [ADR-0246](../architecture/adr/0246-save-avalanche-forecasts-each-night.md), [feature](../features/avalanche-history.md)): `apps/api/cmd/digest/avalanchehistory.go` and `apps/api/internal/avalanchehistory`.

## Entry points

- **Entry point:** Avalanche history step (`digest` command, `avalancheForecasts`, ADR-0246)
- **Who can reach it:** Same as the `digest` command ([daily-digest.md](daily-digest.md))
- **Authn/authz:** Same as the `digest` command. The two sources need no key
- **Note:** Calls `api.avalanche.org` and `api.avalanche.ca` over HTTPS; writes `avalancheForecasts` and `avalancheZoneTiles` (the day's zone outlines, [ADR-0290](../architecture/adr/0290-area-history-route.md)), public data with no user data, which `firestore.rules` deny to clients. The API and the `medi-alerts` job read both back for today's danger in the evening (`savedday`, MEDI-885), by document ID, at most 5,000 look-ups a process a UTC day; both already have Firestore access. With a look-up they ask `api.avalanche.org` for the center's list of forecasts, or `api.avalanche.ca` for the forecasts of an earlier time, at most 500 calls a process a UTC day and none for an hour after a 403 or 429, and read the answers as the history step does

## Mitigations in place

- **Untrusted answers.** The bottom line goes through the live forecast's sanitiser and a link is kept only when it is http or https. A center or zone ID must be letters, digits and hyphens before it goes into a document ID. A center ID is escaped in the request, and a product ID must be a number. Other texts (names, codes) are stored as given, so a page that shows them must escape them.
- **Outlines.** A zone more than 30 degrees long on a side, or with an unsafe ID, is left out, so a bad outline can't fill the store with tiles.
- **Bounds.** 150 calls a run, 0.3 seconds apart, 3 minutes; 15 seconds a call; the backfills ([Canada](canadian-avalanche-backfill.md), [US](avalanche-history-backfill.md)) have their own caps inside the 3 minutes; 16 MB for the map layer, 8 MB for a list, 2 MB for one forecast. A 403 or 429 stops the calls to that source for the run.
- **No rewriting.** The adapter only creates documents, so a changed or hostile later answer can't alter a stored record.
- **Clients.** `firestore.rules` deny every read and write of every collection. The emulator test checks a client's read, write and delete of this one.
- **Samples stay out of prod.** A real project refuses `-avalanche-samples` before anything is built.

## Open risks

| ID           | Risk                                                                                                                                                                                                                                           | Severity | Status | Owner | Mitigation / next step                                                                                                   |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------------------------------ |
| R-MEDI-674   | The US list and problems samples are the short answers quoted in the ticket, because the build sandbox can't reach avalanche.org. A center with another layout would show as `centers_failed` or `products_failed`, and its days would be lost | low      | open   | Andy  | Check the counts in the first prod run's log, and record the samples again (`TestCaptureSnapshots`, `-tags integration`) |
| R-MEDI-674-2 | A center that always answers 403 would stop the US centers after it in every run                                                                                                                                                               | low      | open   | Andy  | The log names the center; `sources_blocked` is above 0                                                                   |
