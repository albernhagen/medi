---
title: Eight forecast models in two Open-Meteo requests, with snow and rain water split by the API
status: accepted; ADR-0278 adds a third request, for the air aloft; its rain or snow split for models other than NBM and RRFS superseded by ADR-0330
---

# ADR-0123: Eight forecast models in two Open-Meteo requests, with snow and rain water split by the API

## Context

The forecast compared five models in one Open-Meteo request of 25 variables over 16 days, which cost 14.29 weighted calls. Most of those variables were per-model copies of fields that need one value for the point (apparent temperature, humidity, cloud layers, visibility, weather code, sunrise). NOAA's AI model (AIGFS), ICON and RRFS were missing. The page also added `showers` to `rain`, but in ECMWF and AIFS showers include convective snow, so cold storms showed rain: on 2027-01-02, about 20°F at Red Mountain Pass, ECMWF had 0.58 in of water, all snow, and 0.12 in of showers drawn as rain.

## Decision

- **Request 1, every model:** `ncep_nbm_conus`, `ecmwf_ifs`, `ecmwf_aifs025_single`, `gfs_seamless`, `ncep_aigfs025`, `gem_seamless`, `icon_seamless`, `ncep_rrfs_conus`; hourly temperature, precipitation, rain, snowfall, wind speed, direction and gusts, freezing level, cloud cover and snow depth; no daily variables; 14 days. Cost 8.0.
- **Request 2, the point:** no `models` parameter (Open-Meteo's best match); hourly apparent temperature, humidity, precipitation chance, low, middle and high cloud, visibility, weather code and day or night; daily sunrise and sunset; 14 days. Cost 1.1. It uses the same cache, saved answers and budget as request 1. When only it fails, the forecast is still returned without conditions.
- **Water split, in the API:** for NBM and RRFS, which send their own snowfall, rain water is `rain` and snow water is `precipitation` minus `rain`. For the others, snow water is Open-Meteo's `snowfall / 7` and rain water is `precipitation` minus that. Neither goes below 0. The API sends `snowWater` and `rainWater` per model and hour in place of `rain` and `showers`.
- **RRFS keeps its own snowfall,** like NBM (ADR-0109). AIGFS and ICON are converted from 7 to 1 like the others.
- **Consensus:** each model gets `inConsensus`; AIGFS is false. Every low, middle and high across models (page shading, headline, median row, the snow ratio's median temperature, the dashboard's spread) uses only models in consensus. AIGFS still shows as its own line or row.
- **Wind direction for the AI summary** is the mean of the day's hourly directions as unit vectors, since the daily dominant direction is no longer asked for.
- The dashboard's small snow and wind request keeps its own list of the five earlier models.

## Consequences

- A forecast costs 9.1 weighted calls instead of 14.29, with three more models.
- `GET /weather/forecast` changes shape: per-model `apparentTemperature`, `precipitationProbability`, `weatherCode`, `rain` and `showers` are gone; a top-level `conditions` object, `daily.sunrise` and `daily.sunset`, and each model's `kind` and `inConsensus` are new. The web page is the only client and changes in the same PR.
- The forecast is 14 days long, not 16 (`MEDI_APP_FORECASTDAYS` default).
- A point's conditions can be missing while its models are not; clients must treat `conditions` as optional.
