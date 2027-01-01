# Add, correct and check official places

The [official places](../features/official-places.md) are one file, `apps/api/internal/officialplaces/places.yaml`. Change it in a pull request.

## Add a place

1. Copy an entry of the same state and change every field. The table in [official places](../features/official-places.md#architecture) has the rule for each.
2. Take the name from the [US Geographic Names Information System](https://edits.nationalmap.gov/apps/gaz-domestic/public/search/names) or the [Canadian Geographical Names Database](https://geonames.nrcan.gc.ca/). Put what people call it in `alsoCalled`. Leave out a name that means a different place, such as a town miles away: a search for the town must not answer this place.
3. Point: a pass's highest point on the road or trail, or a peak's summit. A ski area's point is on its slopes, at or above the base area and usually between base and mid-mountain. `elevationFeet` is the ground height at that point, not the resort's published base elevation. The live check accepts an elevation within 300 ft of the looked-up height, so an older entry it has not corrected may differ by that much; write a new or corrected one from the ground height. OpenStreetMap is a fine source for a few points. Don't copy a large part of it: its license then covers our list too.
4. Check the file, then the new entry against the live lookups (below).

## From a candidate

The [Admin page](../features/admin-status.md) lists spots that two or more users saved as custom places. To add one, follow [Add a place](#add-a-place). The row is only a lead:

- **Never copy its name into the file.** A user typed it, it may be personal, and the repository is public. Use the register's name.
- Its point is rounded to about half a mile and its elevation to 100 ft. Find the real point and ground height.
- The row stays after the place is added, because the users' areas stay custom.

## Correct a place

Change any field but `id`. Later data may point at the ID, so it stays even when the name was wrong. If a place must go, delete the entry and never use its ID again: `git log -S '<id>' -- apps/api/internal/officialplaces/places.yaml` shows whether one was used before.

## Check the list

From `apps/api`:

```sh
go run ./cmd/officialplaces check -offline       # the file alone, no network

export MEDI_APP_USERAGENT=https://example.org/contact   # your contact URL, never a personal email
go run ./cmd/officialplaces check molas-pass-co alta-ut # the entries you changed
go run ./cmd/officialplaces check                       # every entry, 10 to 20 minutes
```

For each entry the live check asks OpenStreetMap's Nominatim once, USGS once and Photon at most twice, with 1.5 seconds between entries. When USGS has no answer it asks Open-Meteo. These services are free and shared, so check every entry only after a large change, one run at a time. Otherwise name the entries. The Open-Meteo calls don't count in the API's daily total in Firestore: at most one an entry.

It prints one line for each problem and exits with 1 if there is any:

| Line                                                               | What to do                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| ------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `the file says 10910 ft, the elevation lookup (usgs) says 9000 ft` | More than 300 ft apart. First check the point, then the elevation. For a ski area, a point uphill of the base lodge is correct: after a `usgs` answer, set the elevation to the looked-up ground height. `open-meteo` is a coarse model, often used in Canada: near a summit it can be hundreds of feet low, so trust a published elevation over it. A ski area's published base elevation is for lower ground than its point, so don't use it: keep the file's value and say why (below) |
| `no feature called ["Molas Pass"] is within 1 mile of the point`   | Find the place on [openstreetmap.org](https://www.openstreetmap.org). Correct the point, or add the name the map uses to `alsoCalled`. A zone that isn't on the map, or a large lake whose middle is far off, can stay                                                                                                                                                                                                                                                                    |
| `... lookup failed: ...`                                           | The service didn't answer. Run the check again for that entry                                                                                                                                                                                                                                                                                                                                                                                                                             |

An entry you decide to leave as it is still fails the check. Say why in the pull request and add it below.

## Known exceptions

The live check of 2026-12-31 found no feature with the name of these 24 entries within 1 mile, and they were left as they are after a review by hand. Their elevation is within 300 ft. The map puts the name at the middle of a large ski area, lake, park or town, while the entry's point is on the ski area's slopes, at the road's end or at the road's summit; or it has no feature of that name. The command may still report `no feature called ...` for them.

| State or province | Entries                                                                                                                             |
| ----------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| Colorado          | `buttermilk-co`, `steamboat-co`, `breckenridge-co`                                                                                  |
| Utah              | `logan-canyon-summit-ut`, `cedar-breaks-ut`                                                                                         |
| Wyoming           | `grand-targhee-wy`, `sherman-summit-wy`                                                                                             |
| Idaho             | `silver-mountain-id`, `priest-lake-id`, `sun-valley-id`                                                                             |
| Montana           | `jewel-basin-mt`                                                                                                                    |
| New Mexico        | `valles-caldera-nm`, `emory-pass-nm`                                                                                                |
| Washington        | `49-degrees-north-wa`                                                                                                               |
| British Columbia  | `whistler-blackcomb-bc`, `joffre-lakes-bc`, `revelstoke-mountain-resort-bc`, `big-white-bc`                                         |
| Alberta           | `sunshine-village-ab`, `mount-norquay-ab`, `canmore-nordic-centre-ab`, `marmot-basin-ab`, `maligne-lake-ab`, `columbia-icefield-ab` |
