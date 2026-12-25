# Probability view on the forecast page

The snow field on `/forecast` has a switch between two views (MEDI-91). **Models** is the field as it was: each model's line and the shading from the lowest to the highest model. **Probability** turns the snow total, precipitation and wind charts into percentile bands from the GFS, ECMWF and GEM ensembles, and adds each day's chance of 1, 6 and 12 inches of snow. An ensemble runs one model many times with small changes; its runs are called members, and their spread shows how likely each outcome is. The Next.js server gets the numbers from the API's [`GET /weather/probabilities`](weather-probabilities.md).

One in, one out: the switch reuses the existing charts; no screen, navigation link, setting, store or endpoint is added.

## Product

- The switch sits at the top of the snow field, labelled "Chart view". It is two radio buttons, so Tab reaches it, the arrow keys move between Models and Probability, and screen readers say which is chosen. A status line under it says what the charts now show; screen readers hear it when it changes.
- The page opens on Models. Probability can be picked once the probabilities arrive.
- **Bands** (design.md, Ensemble percentiles): the outer band runs from the 10th to the 90th percentile, the inner band from the 25th to the 75th, and the median is the line. The bands and the model shading never share a chart: in Probability, the snow total, "Precipitation total" (rain and snow as water, a running total from the first hour) and "Wind" rows show only bands. Temperature has no probabilities, so it keeps its model lines in both views.
- **The snow stake** reads the bands at its hour, in words: "Likely 3.1 to 7.0 in" (25th to 75th), "Possible 1.0 to 9.2 in" (10th to 90th), the median, and how many members are behind it. The same words are in the card beside the stake above 700 px. Wind also gives the likely gust range.
- **Chance of snow by day**: a table under the charts with each day's chance of at least 1, 6 and 12 inches and the member count. Its caption names the ensembles and the total members. A day no member fully covers (past the run, or the last part day) shows dashes, heard as "no data", and 0 members. A chance between 0 and 0.5% shows "<1%" (screen readers hear "under 1%"), so a small chance never reads as none. The table has five short columns, so it fits a 360 px screen without scrolling sideways.
- Under the table, a note says ensembles run on a coarse grid, about 25 km across, so they can miss local mountain effects.
- Numbers are the combined ensemble: every model's members together, each model weighted equally (ADR-0052).
- **Band style is waiting for Andy (MEDI-69).** Claude picked it so the build could start; Andy judges it from screenshots of the live page.

### When there are no probabilities

| Case                                               | What the switch shows                                                                                                                                                                                                                               |
| -------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Still loading                                      | Models chosen, Probability turned off, and "Loading the probabilities. The models view shows until they arrive." At most 20 seconds                                                                                                                 |
| Failed, timed out or unreadable                    | Models chosen, Probability turned off, and "Medi couldn't load the probabilities. Try again in a few minutes. The models view still works."                                                                                                         |
| Daily Open-Meteo cap reached                       | The same, with "Try again tomorrow"                                                                                                                                                                                                                 |
| The ensemble starts at another hour than the field | The same, saying the probabilities didn't line up. Totals run from each answer's first hour, so bands from a different start would sit on a different baseline from the models. This can happen when the two answers were cached at different times |

## Architecture

- `app/forecast/page.tsx` (entry point) starts `loadProbabilities` (`load.ts`) with the discussion, before it awaits the forecast. `forecast-screen.tsx` puts the field in a React `Suspense` boundary: the fallback is the field in its models view with the switch loading, and `LiveField` draws it again with the answer. A slow or failed answer never holds up the forecast. The field is drawn anew when the answer comes, so a stake moved in the first seconds goes back to its start hour.
- `lib/medi-api-client.ts` (adapter) calls `GET /weather/probabilities` with its own 20-second timeout. `toApiProbabilities` checks the answer: local times and dates, at most 384 hours, every series as long as the times, percentiles as numbers in order, whole member counts of 0 or more, and chances from 0 to 100 or null. Anything else is "unavailable".
- `app/forecast/probabilities.ts` (domain, no React): the port (`WeatherProbabilitySource`), `lookUpProbabilities`, `toProbabilityView` (lines the combined ensemble up with the field's hours by local time and offset), the words at the stake and the chance text. **The band edges are `BANDS` in this file; the colours are the `--band-outer`, `--band-inner` and `--band-middle` tokens in `globals.css`.** Change those two places to restyle the bands.
- `app/forecast/charts.tsx` draws the switch (`ViewSwitch`), the bands (`Bands`, `BandSnowChart`, `BandWaterChart`, `BandWindChart`), the readings and the chances table (`ChanceTable`), all in plain SVG and HTML.
- Tests: `probabilities.test.ts` (lining up, a start at another hour, missing hours, the thresholds, the words), `probability-view.test.tsx` (the bands on the three rows, the stake words, Models unchanged, the switch, the table, each failure, the loading state, 360 px, band contrast) and `lib/weather-forecast-client.test.ts` (the adapter).
- Security: [weather probabilities](../security/weather-probabilities.md).
