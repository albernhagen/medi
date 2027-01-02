# Snow map: depth and water over an area

The API serves pictures of snow depth and snow water over an area, and both numbers at a point, from NOAA's daily snow analysis (MEDI-809). The area page's [Maps view](area-maps.md) draws them on Medi's map. Claude reads the numbers with [`get_estimated_snow`](claude-snowpack-tools.md#get_estimated_snow) (MEDI-837).

One in, one out: this adds two API endpoints and replaces nothing. The other snow routes answer for stations only.

## Product

Both routes need a sign-in and count toward the [rate limit](rate-limit.md).

**`GET /snow/map/{layer}/{z}/{x}/{y}`** answers one standard web map tile.

- `layer` is `depth` or `water` (snow water equivalent, the water in the snow). `z` is 4 to 7. `x` and `y` are 0 to 2^z - 1, with `y` counted from the north.
- The answer is a PNG of 1024 by 1024 pixels, transparent where there is no data. A browser may keep it for an hour.
- At zoom 7 a tile already shows every cell of the analysis. When the map is zoomed in further, enlarge that tile.
- An unknown layer, or a zoom or number out of range, answers 400.

**`GET /snow/map/point?latitude=&longitude=`** answers the numbers at a point.

```json
{
  "depthInches": 34.25,
  "waterInches": 11.73,
  "depthValidAt": "2026-12-31T12:00:00Z",
  "waterValidAt": "2026-12-31T12:00:00Z",
  "units": { "snow": "in" },
  "source": {
    "name": "NOAA National Weather Service, National Operational Hydrologic Remote Sensing Center",
    "url": "https://www.nohrsc.noaa.gov/nsa/"
  }
}
```

- A value is `null` where NOAA has no data, never 0 or a negative number. 0 means no snow.
- `waterInches` is also `null` when it is more than the depth, which can't be right.
- Each layer has its own valid time, the time its analysis is for. They are normally the same.
- Show `source` with the map and the numbers.
- A missing or out-of-range point answers 400.

When NOAA fails twice in a row, both routes answer 502 with the code `source_failed`. They also answer 502, for answers in memory too, when NOAA hasn't given the analysis's valid time for 24 hours.

**Coverage.** The lower 48 states and Canada to about 54 degrees north, on a grid of about 1 km. Northern British Columbia, Yukon and Alaska have no data. The analysis comes from a model and measurements, so it can differ from a station: on 2026-12-30 it was within 0.4 inches of water at four SNOTEL stations.

**Colours.** The pictures have NOAA's own. Its depth steps, in inches:

| Depth      | Colour      |
| ---------- | ----------- |
| 0 to 0.39  | transparent |
| 0.39 to 2  | `#abc1bf`   |
| 2 to 3.9   | `#66c1c4`   |
| 3.9 to 9.8 | `#63a9cb`   |
| 9.8 to 20  | `#5079c8`   |
| 20 to 39   | `#3c3fc2`   |
| 39 to 59   | `#5720c3`   |
| 59 to 98   | `#7d01bb`   |
| 98 to 197  | `#b404b1`   |
| 197 to 295 | `#a91377`   |
| 295 to 394 | `#992b50`   |
| 394 to 787 | `#8b4545`   |

Water has its own steps and colours, in inches, with NOAA's millimetres:

| Water        | Millimetres  | Colour      |
| ------------ | ------------ | ----------- |
| 0 to 0.04    | 0 to 1       | transparent |
| 0.04 to 0.20 | 1 to 5       | `#80a5c0`   |
| 0.20 to 0.39 | 5 to 10      | `#5f7eb5`   |
| 0.39 to 0.98 | 10 to 25     | `#4448ab`   |
| 0.98 to 2    | 25 to 50     | `#462ca7`   |
| 2 to 3.9     | 50 to 100    | `#501490`   |
| 3.9 to 5.9   | 100 to 150   | `#8722a4`   |
| 5.9 to 9.8   | 150 to 250   | `#9b3394`   |
| 9.8 to 20    | 250 to 500   | `#bd589a`   |
| 20 to 30     | 500 to 750   | `#bd7290`   |
| 30 to 39     | 750 to 1000  | `#c38e96`   |
| 39 to 79     | 1000 to 2000 | `#b39e99`   |

Both tables are from the service's `/legend?f=json`, read on 2027-01-01 (layer 3 for depth, layer 7 for water).

## Architecture

- `apps/api/cmd/api/snowmap.go` reads the request and writes the answer.
- `apps/api/internal/snowmap` (domain) checks the tile or point, keeps answers in memory and owns the `Source` port. `tilecache.go` holds up to 32 MB of pictures.
- `apps/api/internal/providers/nohrsc` implements `Source` over NOAA's ArcGIS map service: pictures from `/export`, values from `/identify`, valid times from `/2/query` (depth) and `/6/query` (water). It converts metres of depth and millimetres of water to inches, and accepts only a PNG of the asked size.
- **Memory:** answers are kept until there is a new analysis, which is checked at most once an hour. Failures are not kept, except that a failed check is not repeated for 15 seconds. While a check is slow or failing, the last valid time stands in, for at most 24 hours after NOAA last gave it: an answer in memory waits at most 1 second for each layer's check. A point is rounded to a thousandth of a degree, about 100 m, so that close points share an answer.
- **Limits:** 2 requests to NOAA at once, 5 seconds each, one retry, 12 seconds in all for one answer (the wait for the valid time included), and 5,000 requests a UTC day per process.
- **Made-up data:** `apps/api/cmd/mockproviders/snowmap.go` ([made-up data](mock-data.md)).
- **Tests:** in the same folders. Their values were read from the live service on 2026-12-31; the pictures are blank ones, because the build can't reach NOAA. `go test -tags integration ./internal/providers/nohrsc` asks the live service.
- Why the API serves the pictures: [ADR-0348](../architecture/adr/0348-snow-map-pictures-through-the-api.md). Security: [snow map](../security/snow-map.md).
