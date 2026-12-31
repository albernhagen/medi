# Mountain regions

MEDI-775, [ADR-0321](../architecture/adr/0321-mountain-regions-and-the-rest-of-the-state.md).

## Product

Forecasters talk about ranges, corners of a state, passes and ski areas, and never counties. Medi looks up an area's county. This table connects the two: Ouray County, Colorado is in the San Juans, in southwest Colorado, with Red Mountain Pass, Telluride and Silverton. [What Chris Tomer says](tomer-video-summary.md) uses it to keep what he says for an area apart from what he says for the rest of its state. Medi's [morning summary](ai-summary.md) uses it to take the numbers for the area's mountains from a forecast discussion that covers several.

It covers the mountain counties of Colorado, Utah, Wyoming, Idaho, Montana, New Mexico and Washington, and the mountain divisions of British Columbia and Alberta. For a county that isn't in it, the video summary works with the county and state only, and the morning summary gets no region.

One in, one out: adds no screen, setting, store or endpoint.

## How it works

`apps/api/internal/region` holds the table in `table.go`. `region.Of(county, state, country)` returns the county's region and the state's other regions. It makes no network call and knows nothing of video or email. The morning summary's input takes the county's region only ([summary input bundle](summary-input-bundle.md)).

| Field        | Holds                                                                                                       |
| ------------ | ----------------------------------------------------------------------------------------------------------- |
| `name`       | What to call it: "San Juans"                                                                                |
| `corner`     | Its part of the state: "southwest Colorado"                                                                 |
| `alsoCalled` | Other words forecasters use. A wide one may stand for several regions: "northern mountains"                 |
| `places`     | Well-known passes, ski areas, peaks and towns in its counties or on their border. One may be in two regions |

The county and state come from the location lookup (OpenStreetMap's Nominatim, [location lookup](location-lookup.md)). Canada has no counties there: the lookup gives a regional district ("Regional District of Kootenay Boundary") or, in Alberta, an improvement or municipal district ("Improvement District No. 9", which is Banff National Park). Case, punctuation and words such as "County" and "Regional District of" don't count.

## Changing the table

- A county belongs to one region at most. A test checks every state.
- Check a new county or place against a source below.
- The morning summary's input holds the region, so a change to it is a change of input: a stored summary is written again once it is 6 hours old or a new day starts.
- The video summary keeps its answers for one video, so a change shows from the next video on. To show it at once, raise `CurrentFormat` in `internal/videosummary` ([how](tomer-video-summary.md#changing-the-fields)).

## Sources, and what was checked on 2026-12-31

| What                                                                                        | Checked against                                                                                                                        | Result                                                                        |
| ------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| All 169 US counties                                                                         | US Census Bureau county boundaries, as published in the npm package `us-atlas` 3.0.1                                                   | Every name is a county of its state                                           |
| The 88 US places that are towns in GeoNames under the same name                             | [GeoNames](https://www.geonames.org/) coordinates, from the npm package `all-the-cities` 3.1.0, placed inside the Census county shapes | Each is in a county of its region                                             |
| British Columbia's Kootenay Boundary                                                        | A recorded place search answer in the repo (`internal/providers/photon/testdata`)                                                      | Same name                                                                     |
| Passes, ski areas and peaks, Colorado's from the ticket and the rest from general knowledge | Nothing: the build could reach no gazetteer that has them                                                                              | **Not checked.** The USGS Geographic Names Information System has the US ones |
| The other names of Canadian divisions, and which places are in them                         | Nothing: the build could not reach Nominatim                                                                                           | **Not checked.** A wrong name only means the county and state are used alone  |

The regions themselves are a judgment, not a published list. Left out on purpose: counties with few mountains or no place forecasters name, such as Colorado's Denver and Montrose or Utah's Tooele.
