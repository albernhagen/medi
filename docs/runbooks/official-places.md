# Add, correct and check official places

The [official places](../features/official-places.md) are one file, `apps/api/internal/officialplaces/places.yaml`. Change it in a pull request.

## Add a place

1. Copy an entry of the same state and change every field. The table in [official places](../features/official-places.md#architecture) has the rule for each.
2. Take the name from the [US Geographic Names Information System](https://edits.nationalmap.gov/apps/gaz-domestic/public/search/names) or the [Canadian Geographical Names Database](https://geonames.nrcan.gc.ca/). Put what people call it in `alsoCalled`.
3. Point: a pass's highest point on the road or trail, a peak's summit, a ski area's base lodge. OpenStreetMap is a fine source for a few points. Don't copy a large part of it: its license then covers our list too.
4. Check the file, then the new entry against the live lookups (below).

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

| Line                                                               | What to do                                                                                                                                                                                                             |
| ------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `the file says 10910 ft, the elevation lookup (usgs) says 9000 ft` | More than 300 ft apart. First check the point, then the elevation. `open-meteo` is a coarse model, often used in Canada: near a summit it can be hundreds of feet low, so trust a published elevation over it          |
| `no feature called ["Molas Pass"] is within 1 mile of the point`   | Find the place on [openstreetmap.org](https://www.openstreetmap.org). Correct the point, or add the name the map uses to `alsoCalled`. A zone that isn't on the map, or a large lake whose middle is far off, can stay |
| `... lookup failed: ...`                                           | The service didn't answer. Run the check again for that entry                                                                                                                                                          |

An entry you decide to leave as it is still fails the check. Say why in the pull request.
