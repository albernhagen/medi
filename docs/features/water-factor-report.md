# Raw against adjusted water report

MEDI-359, [ADR-0207](../architecture/adr/0207-held-out-report-for-the-water-factor.md).

## Product

No user-visible change; raw totals stay the default. A command prints how far raw and adjusted forecast water were from what the stations measured, on days the [water factors](water-factor.md) were not fitted to. It is the evidence for deciding whether the adjusted figure may become the default. To run it and read it, follow the [runbook](../runbooks/water-factor-report.md).

## What it compares

- **Days.** The newest 14 days, ending yesterday (UTC), are held out. The factors are fitted again on the 60 days before them, with the same rules as the nightly ones. The stored factors are not used for the numbers: the held-out days are in them.
- **Locations.** Every location with stored factors, at the station stored with them, for all 8 models.
- **Totals.** Raw is the 1-day-ahead forecast water summed over the held-out days that have both a forecast and a measurement. Adjusted is raw times the refitted factor.
- **Error.** The size of the difference between a total and the measured total, in inches.

The first table has one line per model and one for all models: the mean error of raw and adjusted, how many locations each was nearer at, and how many were tied, had no data or had no factor. The second has one line per station, model and location, with the totals behind it.

- **No data:** no held-out day has both a stored forecast and measured water. Never shown as an error of 0.
- **No factor:** the fit days give no factor, for example because fewer than 20 have both values. The raw total is shown; nothing is compared.

## Architecture

- `apps/api/internal/waterfactor/holdout.go` (domain): `CompareHeldOut` picks the days, refits, compares and counts, through two read-only ports, `Locations` and `History`. Tests: `holdout_test.go`.
- `apps/api/cmd/waterreport`: `history.go` adapts the stored daily water to `History`; `main.go` parses the settings and prints. `main_test.go` seeds a fake Firestore through the adapters that write each collection in production, then checks the report, that nothing is written, and that no host but Firestore is called.
- Reads added to the adapters that own each collection: `firestorefactors.Locations`, `firestorewater.Water`, `firestorerecords.WaterAhead` and `firestorebackfill.WaterAhead`. The two that read many documents share `firestorerest.GetDocuments`.
- **Cost.** About 150 Firestore document reads a location: 74 measured days a station, 74 forecast records and 1 backfill document. At the 500-location cap that is about 75,000 reads, 25,000 above the free 50,000 a day.

## Not working yet

Nothing stores factors until the nightly scores job lands (MEDI-336). Until then the report says no location has stored factors.

Security: [water-factor-report](../security/water-factor-report.md).
