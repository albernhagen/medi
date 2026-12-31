# MEDI-340: Can long-term precipitation maps scale forecast water to the terrain?

## Answer

**Not proven. Don't build it yet, and don't drop it.** The idea: multiply a model's forecast water by a map factor, the long-term monthly precipitation at the point divided by its average over the model's grid cell.

| What the ticket asked for                                                                      | Result                                                                                                                             |
| ---------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| Licence terms of PRISM (Oregon State University) and PCIC (Pacific Climate Impacts Consortium) | **Not confirmed.** No terms page could be opened. The questions to settle are below.                                               |
| Storage and hosting cost                                                                       | **Estimated.** About 0.4 GB for the US and Canadian mountain West. $0 a month inside Cloud Storage's free 5 GB.                    |
| Map factor against station factor and water at 28 stations                                     | **Not done.** The maps, the station readings, the past forecasts and the list of 28 stations were all out of reach. Plan is below. |
| A map source for Alberta and the Yukon                                                         | **Candidates only.** Check Daymet first. None is confirmed usable.                                                                 |
| Recommendation                                                                                 | **Change:** settle the terms, then run the comparison. Build only if it passes.                                                    |

Two findings from this repo support going on, and three change the design:

- Alberta's snow records show why it matters. Of two stations 22 km apart and 40 m apart in height, one gained more snow water in all 33 winters compared, typically 47% more.
- Hosting cost is not an obstacle.
- The factor must change partway through a forecast, because two models switch to a coarser grid after about two days.
- Medi can't currently tell which grid cell Open-Meteo answered from, and the factor needs that.
- The map corrects only where water falls inside a grid cell. It can't correct a model that is too dry everywhere, which the station factor also covers.

## What could not be reached

The build sandbox allows only package registries. The proxy refused each of these hosts on 2026-12-31 (`host is not on the allow list`):

- Maps: `prism.oregonstate.edu`, `services.nacse.org`, `www.pacificclimate.org`, `data.pacificclimate.org`, `services.pacificclimate.org`, `climatena.ca`, `daymet.ornl.gov`, `daac.ornl.gov`, `chelsa-climate.org`, `worldclim.org`, `zenodo.org`
- Stations: `wcc.sc.egov.usda.gov` (SNOTEL, the US snow stations), `www.env.gov.bc.ca`, `open.canada.ca`
- Past forecasts: `previous-runs-api.open-meteo.com`, `archive-api.open-meteo.com`, `historical-forecast-api.open-meteo.com`
- Others: `claude.ai` (the review document), `cloud.google.com` (prices), `web.archive.org`

The repo doesn't fill the gap. It mentions the review's 28 stations in passing ([forecast models](../features/forecast-models.md)) but doesn't list them. No station factor result is stored: the forecast API still uses an empty store (`weather.NoStationFits` in `apps/api/cmd/api/app.go`). The British Columbia sample files are made up.

Statements marked "from memory" below are the author's background knowledge. Nobody checked them here, so treat them as leads.

## Licences and map sources

| Source                                       | Covers                    | From memory, not checked                                                                                                                 | Use for Medi                                                                     |
| -------------------------------------------- | ------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| PRISM 800 m normals, Oregon State University | Lower 48 states           | 1991 to 2020 monthly normals, free to download, credit required. Terms for hosting a copy: unknown.                                      | First choice for the US.                                                         |
| PCIC's PRISM normals, University of Victoria | British Columbia          | About 800 m, monthly, for 1981 to 2010 or earlier. Terms: unknown.                                                                       | First choice for British Columbia.                                               |
| Daymet, Oak Ridge National Laboratory        | US, Canada and Mexico     | 1 km, daily and monthly from 1980, open NASA data. A normal has to be averaged from the yearly files. Few stations feed it in the north. | Check first for Alberta and the Yukon. One map for both countries, with no seam. |
| CHELSA                                       | World                     | About 1 km, monthly normals for 1981 to 2010, open licence. Models wind against slopes, not station fits.                                | Second choice for Alberta and the Yukon.                                         |
| ClimateNA, University of British Columbia    | North America             | Partly built from PRISM. Free for non-commercial use; terms for hosting its output unknown.                                              | Third. Two sets of terms may apply.                                              |
| PCIC's daily grid for the northwest          | BC, Alberta and the Yukon | About 6 km.                                                                                                                              | Too coarse: it can't tell a ridge from the valley below.                         |
| WorldClim                                    | World                     | About 1 km, 1970 to 2000. Restricts redistribution and commercial use.                                                                   | Avoid unless the others fail.                                                    |

Using PRISM and PCIC together leaves a seam: a model cell across the border needs both maps, and they may cover different years.

For each source chosen, record the exact wording, page address and date for these questions:

1. May Medi keep a copy in a private bucket?
2. May an invite-only, non-commercial site show numbers worked out from it? Does the answer change if Medi stops being invite-only or non-commercial?
3. May extracts go in this public repo? It is under the MIT licence, which the project can't grant for someone else's data. Until this is answered, commit no map values.
4. What credit line is required, and where must it show?

If a page doesn't answer a question, write to the owner. Silence is not permission.

## Storage and cost

Assumes one value per cell and month, in whole millimetres (2 bytes), on PRISM's grid of 1/120 of a degree (about 800 m). Sizes are before compression.

| Area                                                      | Cells      | 12 months |
| --------------------------------------------------------- | ---------- | --------- |
| US West (31 to 49° N, 102 to 125° W)                      | 5,961,600  | 143 MB    |
| Western Canada and the Yukon (48 to 70° N, 110 to 141° W) | 9,820,800  | 236 MB    |
| **Both**                                                  | 15,782,400 | 379 MB    |

- **Hosting: $0 a month.** Medi's region has 5 GB of free storage a month ([first deploy](../runbooks/first-deploy.md)), and the state bucket uses under 1 MB of it. Outside the free tier it would be about $0.01 a month, at $0.02 per GB (price from memory).
- **Store the normals, not the factors.** Ready-made factors for six grid sizes at 1 byte each would take 1.1 GB, and a model changing its grid would mean rebuilding them.
- **One file per square degree** is 346 KB. A point needs one file, or up to four when its model cell crosses an edge. That is at most 1.4 MB per lookup, and the API can keep recent files in memory.
- **Not in the container image.** The image registry is free only to 0.5 GB and keeps 10 copies.

## What Alberta's snow records show

The repo holds daily snow water for 16 Alberta stations ([source and licence](../../apps/api/internal/providers/absnow/data/README.md); contains information licensed under the Open Government Licence - Canada). For each winter from 1985 to 2025, this takes the gain from November 1 to March 1, using the nearest reading within 3 days. It then divides one station's gain by the other's. The pairs are every one within 40 km (25 miles, the farthest Medi pairs a place with a station for its scores).

| Pair                                    | Apart | Height difference | Winters | Median ratio | Middle half of winters |
| --------------------------------------- | ----- | ----------------- | ------- | ------------ | ---------------------- |
| Three Isle Lake and Little Elbow Summit | 22 km | 40 m              | 33      | 1.47         | 1.39 to 1.66           |
| Little Elbow Summit and Mount Odlum     | 25 km | 60 m              | 31      | 0.72         | 0.67 to 0.79           |
| Three Isle Lake and Mount Odlum         | 31 km | 100 m             | 29      | 1.09         | 1.03 to 1.16           |
| Lost Creek South and Mount Odlum        | 38 km | 70 m              | 29      | 1.41         | 1.36 to 1.50           |

- **The differences are large and repeat.** Three Isle Lake gained 24% to 106% more than Little Elbow Summit, in every one of the 33 winters. A long-term map can capture a difference that repeats.
- **Height doesn't explain them.** The stations in each pair are within 100 m of each other in height, so a correction by elevation alone would miss most of it.
- **A station's factor may not travel.** In three of the four pairs, one station typically gained 39% to 47% more water than the other. If a coarse model gives both about the same forecast, a factor fitted at one is wrong at the other by about that much.

These are snow on the ground, not precipitation: melt and wind are in them. Four pairs in one part of the Rockies don't prove a map gets the ratios right. They do give a free check: a good map's November to February ratios for these pairs should come close.

## Design changes needed before building

1. **The grid cell changes during the forecast.** GFS uses the 3 km HRRR for two days, then 13 km. In Canada and the far northern US, GEM uses a 2.5 km model for about 40 hours, then 10 to 15 km (`apps/web/app/forecast/model-lines.ts`). The factor needs a size per model and hour. A 3 km cell holds about 15 map cells and a 25 km cell about 1,000, so expect small corrections early and larger ones later.
2. **The cell itself isn't known.** Medi asks for eight models at once, and the answer has one latitude and longitude for all of them (`apps/api/internal/providers/openmeteo/models.go`). From memory, Open-Meteo by default may pick a neighbouring cell nearer the point's elevation; Medi sends no setting for this. Averaging over a square centred on the point is the fallback. The comparison should measure how much that choice moves the factor.
3. **NBM may be corrected twice.** This US blend is already corrected against observations. Judge it separately, and expect to leave it out.
4. **Look up the exact point.** Forecast points are rounded to about 1 km ([call budget decision](../architecture/adr/0048-open-meteo-cache-and-daily-call-cap.md)), which can move a ridge into the next map cell.
5. **Don't use it for a place's other elevations.** Medi works those out at the same coordinates, and the map holds only the height of its own cell.

The station factor contains both the model's general bias and the terrain effect. The map holds only the terrain effect. So the best result may be the map factor times one bias per model and region, learned from many stations. The comparison should test that too.

## The comparison to run

**Stations.** The review's 28 US stations and about the same number in British Columbia with both a gauge and a snow pillow. Alberta's record in the repo ends in July 2025, so its four pairs can only check the map's ratios, not forecasts. The repo has no Yukon stations, so a map there would ship unchecked unless some are found.

**Period.** December 1, 2025 to March 31, 2026. Fit the station factor on the first 60 days with the current rules ([water factor](../features/water-factor.md)), then judge everything on the last 61. The map needs no fitting.

**Compare, for each model and for forecasts 1, 2 and 3 days ahead:**

- raw forecast water
- the station factor at its own station
- the station factor borrowed from the nearest other station, which is what a place away from a station gets
- the map factor
- the map factor times a regional bias, fitted without the station being judged

**Pass if all three hold,** counting forecasts 1 day ahead and adding up each station's errors over all models but NBM:

- The map beats raw at 20 or more of the 28 US stations. By luck alone that happens 1.8% of the time, or more often if neighbouring stations share the same storms.
- It beats raw at the same share (71%) of the British Columbia stations.
- It beats the borrowed station factor on average error. It need not beat the station factor at its own station, which was fitted there.

If the map fails to beat raw in the US, drop the idea.

**A pass at snow stations flatters the map.** From memory, PRISM is itself fitted to SNOTEL stations, so it is at its best there. Include some gauges that PRISM doesn't use, if any can be found.

**Cost.** Past forecasts cost about 21 weighted Open-Meteo calls a station by the repo's formula (2.4 × 121 / 14), so about 1,160 for 56 stations. The free tier allows 10,000 a day. A request is limited to 70 days in Medi's client, so each station needs two.

## Options

| Option                                 | Cost                                                          | Risk                                                                      |
| -------------------------------------- | ------------------------------------------------------------- | ------------------------------------------------------------------------- |
| Build now                              | A bucket, an import job, a lookup and changes to the forecast | May break a licence, and could make forecasts worse with nobody noticing  |
| **Change: terms, then the comparison** | Four small tickets; $0                                        | Delays the feature                                                        |
| Drop                                   | None                                                          | Places away from a station keep raw water or a factor from another valley |

## Recommendation

**Change: settle the terms, then run the comparison.** Proposed follow-up tickets, in order:

1. **Andy: put the review's station table in the repo.** Station IDs, measured water, forecast water per model and the station factor. Agents can't open the review document.
2. **Record the licence terms** for PRISM, PCIC and Daymet, answering the four questions above. Go to CHELSA, then ClimateNA, only if Daymet fails. Needs web access.
3. **Fetch the comparison data with a GitHub workflow.** Copy the pattern of the [snow ratio data](../features/snow-ratio-fit-data.md) workflow: a capped script that opens a PR. Commit map values only if question 3 allows it.
4. **Run the comparison** and add the results and a build or drop decision here.
5. **Only on a pass: build it.** This adds a data store and the bucket, so it needs an architecture decision record, a Terraform change and Andy's approval. It should replace the station factor where the map does better, so that a place never gets both.

One question for later: Alaska and the eastern ranges are outside the areas sized above.
