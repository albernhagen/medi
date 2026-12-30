# Forecast sources: outbound links

MEDI-425. Feature: [forecast-sources.md](../features/forecast-sources.md).

The forecast page's Sources section links out to each source's page. These are links only: the browser follows one when the reader presses it. Medi makes no new outbound call, and never embeds or fetches an outside forecaster's content.

## Outbound links

| Link                               | Where the URL comes from                                                              | Checks before it goes in an href                                                                                                                                         |
| ---------------------------------- | ------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Each model's Open-Meteo page       | Fixed addresses in `sources.ts`, by model key                                         | `httpsUrl`                                                                                                                                                               |
| Open-Meteo forecast for the point  | Built from the point's latitude and longitude (finite numbers) with `URLSearchParams` | Finite numbers only; `httpsUrl`                                                                                                                                          |
| Elevation source                   | Fixed USGS or Open-Meteo address                                                      | `httpsUrl`                                                                                                                                                               |
| NWS Area Forecast Discussion       | The API's discussion `url`                                                            | `httpsUrl` and host `forecast.weather.gov` in the API client, then `httpsUrl` again                                                                                      |
| NWS point forecast                 | Built from the point's latitude and longitude with `URLSearchParams`                  | Finite numbers only; `httpsUrl`                                                                                                                                          |
| Environment Canada town page       | The API's town `url`                                                                  | `httpsUrl` and host `weather.gc.ca` in the API client, then `httpsUrl` again                                                                                             |
| Avalanche Canada Mountain Weather  | The API's `mountainWeatherForecast.url`                                               | `httpsUrl` and host `www.avalanche.ca` in the API client, then `httpsUrl` again                                                                                          |
| Avalanche center forecast and home | The API's `forecastUrl` and `center.url` (from avalanche.org or Avalanche Canada)     | http or https in the API client; `httpsUrl` here, so an http address gets no Sources link                                                                                |
| CAIC Regional Discussion           | Fixed `CAIC_URL`                                                                      | `httpsUrl`                                                                                                                                                               |
| Snow station pages                 | The API's station `url`                                                               | `httpsUrl` and host `wcc.sc.egov.usda.gov` or `open.canada.ca` in the API client, then `httpsUrl` again                                                                  |
| Season snowpack source and station | The API's source and station `url`                                                    | `httpsUrl` and the network's own host in the API client (`wcc.sc.egov.usda.gov`; `open.canada.ca` or `gov.bc.ca`; `rivers.alberta.ca`), then `httpsUrl` again in Sources |
| More forecasts                     | `MORE_FORECASTS`, a list in the repo edited by PR                                     | `httpsUrl`                                                                                                                                                               |

Every link has `rel="noreferrer"`, so the destination doesn't learn which page sent the reader. Link text is a React text node, never HTML.

## Risks

| ID         | Risk                                                                                                                                     | Severity | Status | Owner | Decision                                                                                                                |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ----------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-425 | An avalanche center's `forecastUrl` or `center.url` has no host allowlist, so a center account taken over could point it anywhere https. | low      | open   | Andy  | Accept: the same URLs already back the avalanche section's own links (R-MEDI-102); Sources adds the https check on top. |
