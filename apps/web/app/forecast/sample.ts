// Test fixture only: no page imports this file. The sample is trimmed from the Grand Mesa
// 2026-02-19 responses in apps/api/internal/*/testdata (see docs/features/live-forecast.md).
// `sampleForecast()` turns its Open-Meteo hours into the shape GET /weather/forecast returns, so the
// page's rules are tested on the API's shape with real numbers.

import type {
  ApiDailyModel,
  ApiForecast,
  ApiHourlyModel,
  AvalancheSample,
  Value,
} from "./forecast";
import sampleJson from "./sample-forecast.json";

interface OpenMeteoSample {
  timezone: string;
  elevation: number;
  hourly: Record<string, (number | null)[] | string[]>;
}

export interface ForecastSample {
  point: { name: string; latitude: number; longitude: number; elevationFeet: number };
  /** The moment the sample stands for. */
  asOf: string;
  weather: OpenMeteoSample;
  avalanche: AvalancheSample;
  discussion: {
    issuingOffice: string;
    issuanceTime: string;
    productName: string;
    /** The whole discussion, exactly as the office sent it. */
    productText: string;
  };
}

export const SAMPLE = sampleJson as unknown as ForecastSample;

/** Open-Meteo's suffix for each model, and the API's id and name for it, in design.md order. */
const SAMPLE_MODELS = [
  { suffix: "ncep_nbm_conus", id: "NcepNbmConus", name: "NBM" },
  { suffix: "ecmwf_ifs", id: "EcmwIfs", name: "ECMWF" },
  { suffix: "gem_seamless", id: "GemSeamless", name: "GEM" },
  { suffix: "gfs_seamless", id: "GfsSeamless", name: "GFS" },
  { suffix: "gfs_graphcast025", id: "GfsGraphcast025", name: "GraphCast" },
  { suffix: "ecmwf_aifs025_single", id: "EcmwfAifs025Single", name: "AIFS" },
  { suffix: "ncep_nam_conus", id: "NcepNamConus", name: "NAM" },
];

/**
 * Open-Meteo pads a model past the end of its run with zeros (NAM from hour 78 in the sample). The
 * API marks those hours null (MEDI-73); the fixture does the same so it reads like the API.
 */
function lastHourWithData(series: Value[][]): number {
  const length = series[0]?.length ?? 0;
  for (let i = length - 1; i >= 0; i--) {
    if (series.some((s) => s[i] !== null && s[i] !== 0)) return i;
  }
  return -1;
}

export function sampleForecast(sample: ForecastSample = SAMPLE): ApiForecast {
  const raw = sample.weather.hourly;
  const localTimes = raw.time as string[];
  // The sample's hours are Colorado local time in February: MST, UTC-7.
  const times = localTimes.map((t) => `${t}:00-07:00`);
  const dates = [...new Set(localTimes.map((t) => t.slice(0, 10)))];

  const hourlyModels: ApiHourlyModel[] = SAMPLE_MODELS.map((m) => {
    const get = (name: string): Value[] =>
      localTimes.map((_, i) => {
        const v = (raw[`${name}_${m.suffix}`] as Value[] | undefined)?.[i];
        return typeof v === "number" ? v : null;
      });
    const temperature = get("temperature_2m");
    const windSpeed = get("wind_speed_10m");
    const windDirection = get("wind_direction_10m");
    const last = lastHourWithData([temperature, windSpeed, windDirection]);
    const cut = (values: Value[]) => values.map((v, i) => (i > last ? null : v));
    return {
      model: m.id,
      temperature: cut(temperature),
      precipitation: cut(get("precipitation")),
      rain: cut(get("rain")),
      showers: cut(get("showers")),
      snowfall: cut(get("snowfall")),
      windSpeed: cut(windSpeed),
      windGust: cut(get("wind_gusts_10m")),
      windDirection: cut(windDirection),
    };
  });

  // Daily values as the API builds them: totals over the model's hours, partial when some hours of
  // the day have no value.
  const dailyModels: ApiDailyModel[] = hourlyModels.map((h) => {
    const days = dates.map((date) => {
      const hours = localTimes.flatMap((t, i) => (t.startsWith(date) ? [i] : []));
      const snow = hours.map((i) => h.snowfall[i]!).filter((v): v is number => v !== null);
      const temps = hours.map((i) => h.temperature[i]!).filter((v): v is number => v !== null);
      return {
        partial: snow.length > 0 && snow.length < hours.length,
        snowfall: snow.length ? snow.reduce((a, b) => a + b, 0) : null,
        high: temps.length ? Math.max(...temps) : null,
        low: temps.length ? Math.min(...temps) : null,
      };
    });
    return {
      model: h.model,
      partial: days.map((d) => d.partial),
      high: days.map((d) => d.high),
      low: days.map((d) => d.low),
      snowfall: days.map((d) => d.snowfall),
    };
  });

  return {
    point: {
      latitude: sample.point.latitude,
      longitude: sample.point.longitude,
      elevation: sample.point.elevationFeet,
      name: sample.point.name,
      county: "Mesa County",
      state: "Colorado",
      country: "United States",
      countryCode: "us",
      timeZone: "America/Denver",
    },
    models: SAMPLE_MODELS.map((m) => ({ id: m.id, name: m.name, primary: false })),
    hourly: { times, models: hourlyModels },
    daily: { dates, models: dailyModels },
    fetchedAt: sample.asOf,
    source: {
      name: "Open-Meteo",
      url: "https://open-meteo.com/",
      licence: "CC BY 4.0",
      licenceUrl: "https://creativecommons.org/licenses/by/4.0/",
    },
  };
}
