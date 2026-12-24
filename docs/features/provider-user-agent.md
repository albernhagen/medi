# Provider User-Agent

Every call the API makes to an outside provider (NWS, Open-Meteo, avalanche.org, USGS, OpenStreetMap Nominatim) carries a `User-Agent` header. NWS requires one and Nominatim expects one.

## Setting

| Variable             | Read by | Value                                                                                             |
| -------------------- | ------- | ------------------------------------------------------------------------------------------------- |
| `MEDI_APP_USERAGENT` | API     | A contact URL, for example `medi (+https://github.com/albernhagen/medi)`. Never a personal email. |

- `compose.yaml` sets it, along with the other non-secret API settings. No `.env` file is committed.
- Outside compose, export it before running `./bin/api`: `MEDI_APP_USERAGENT="medi (+https://example.org/contact)" ./bin/api`.
- If it is empty or only spaces, the API exits at startup and prints `MEDI_APP_USERAGENT is required`.

## How it works

`internal/providers/httpclient` wraps the HTTP transport and sets the header on a copy of each request. Each provider client takes the value in `NewClient(logger, userAgent)`. Tests in each provider package and in `httpclient` read the header on an `httptest` server.
