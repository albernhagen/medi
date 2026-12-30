# Forecast sources

MEDI-425. Security: [forecast-sources.md](../security/forecast-sources.md).

## Product

The Sources section at the foot of the forecast page links every source the page used for this point to the exact page its data came from, so a reader can check Medi against the original in one press. A source the page didn't use for this point has no line: no avalanche line without an avalanche forecast, no weather office line for a Canadian point or when the discussion didn't load, and so on.

Each line starts with what the source is, then its links, separated by semicolons. Every link's text names where it goes and the site ("National Weather Service GJT forecast discussion, forecast.weather.gov"), never "link" or a bare address. Links open in the same tab, like the page's other outside links.

| Line                     | Shows when                                                  | Links to                                                                                                                                                                                                         |
| ------------------------ | ----------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Each model's page        | The forecast loaded                                         | Each model in the forecast, to its Open-Meteo documentation page (GFS, NBM, AIGFS and RRFS share the NCEP page; ECMWF and AIFS the ECMWF page; GEM, ICON have their own; any other model the general docs page). |
| This point on Open-Meteo | The forecast loaded                                         | Open-Meteo's forecast page opened at this latitude and longitude.                                                                                                                                                |
| Elevation                | The forecast loaded                                         | USGS's Elevation Point Query Service, or Open-Meteo's elevation model page when USGS didn't answer ([elevation fallback](elevation-fallback.md)).                                                                |
| Weather office           | The NWS discussion loaded (US points)                       | The office's Area Forecast Discussion, then the National Weather Service forecast page for this latitude and longitude.                                                                                          |
| Town forecast            | Environment Canada's town forecast loaded (Canadian points) | Environment Canada's page for the town quoted, and Avalanche Canada's Mountain Weather Forecast when the API sent one.                                                                                           |
| Avalanche forecast       | An avalanche forecast loaded                                | The center's forecast for this zone, then the center's home page. A zone name that only repeats the center's id ("CAIC zone") is left out of the text.                                                           |
| Regional Discussion      | The point's avalanche forecast is CAIC's                    | CAIC's site, where the Regional Discussion is.                                                                                                                                                                   |
| Measured snow            | The snow depth or forecast accuracy table found a station   | Each station's own page: a SNOTEL station on the NRCS site, a British Columbia station on open.canada.ca. A station both use is linked once.                                                                     |
| Season snowpack          | The season snowpack loaded (US and Canadian points)         | The data's source, then the station's page when it is a different one, then the licence's statement: the Province of British Columbia is credited when its station is used.                                      |

The Environment Canada credit line stays as it was, with its licence link now reading "open data licence, eccc-msc.github.io".

### More forecasts

Under the list, "More forecasts" shows outside forecasters for points in their region. Each entry has a name, an https URL and a region: either a box of latitudes and longitudes, or a country code with a list of full state or province names as the forecast names them ("Colorado"). With no entry for the point, the heading doesn't show. Medi only links to these: it never embeds or fetches their content.

The list is `MORE_FORECASTS` in `apps/web/app/forecast/sources-more-forecasts.ts`, edited by hand in a PR. It ships empty. The first entry is to be Chris Tomer's mountain weather videos, once Andy gives the exact URL and region.

## Architecture

- `apps/web/app/forecast/sources.ts` (domain, pure functions) turns each API answer into links: `forecastSourceLinks` for the models, the Open-Meteo point page, the elevation source and More forecasts (built into the page's view in `view.ts`); `discussionLinks`, `townLinks`, `avalancheLinks`, `caicLinks`, `stationLinks` and `seasonLinks` for the streamed answers. Every link goes through `sourceLink`, which keeps it only when `httpsUrl` (`apps/web/lib/https-url.ts`, shared with the API client) accepts it.
- `apps/web/app/forecast/sources-view.tsx` renders a line (`SourceLine`), a streamed line (`SourceLineSlot`, in its own Suspense boundary, so a slow answer never holds up the others) and More forecasts.
- `page.tsx` passes the streamed lines to the screen from the answers it already asks for. No new API call or field: every URL was already in an API answer, or is a fixed address, or is built from the point's latitude and longitude.
- Tests: `sources.test.tsx`.
