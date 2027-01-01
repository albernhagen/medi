// Test fixture only: no page imports this file. The sample is trimmed from the Grand Mesa
// 2026-02-19 responses in apps/api/internal/*/testdata (see docs/features/live-forecast.md).
// `sampleForecast()` turns its Open-Meteo hours into the shape GET /weather/forecast returns, so the
// page's rules are tested on the API's shape with real numbers.

import type { ApiDailyModel, ApiForecast, ApiHourlyModel, Value } from "./forecast";
import { toHourly } from "./forecast";
import { addDays } from "./long-range";
import type { ApiProbabilities, ApiProbabilityModel, ApiSpread } from "./probabilities";
import sampleJson from "./sample-forecast.json";

/** avalanche.org's forecast for Grand Mesa, trimmed: the source of `sampleAvalancheBody()`. */
export interface AvalancheSample {
  published_time: string;
  expires_time: string;
  bottom_line: string;
  avalanche_center: { id: string; name: string; url: string };
  zone: string;
  author: string | null;
  hazard_discussion: string | null;
  danger: { lower: number; middle: number; upper: number; valid_day: string }[];
  forecast_avalanche_problems: {
    rank: number;
    name: string;
    likelihood: string;
    location: string[];
    size: string[];
    discussion: string | null;
  }[];
}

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

/**
 * Open-Meteo's suffix for each model, and the API's id, name and kind for it. The sample was recorded
 * before MEDI-275 added AIGFS, ICON and RRFS, so it has five; tests add the others where they need them.
 */
const SAMPLE_MODELS = [
  { suffix: "ncep_nbm_conus", id: "NcepNbmConus", name: "NBM", kind: "blend", ownSnow: true },
  { suffix: "ecmwf_ifs", id: "EcmwIfs", name: "ECMWF", kind: "conventional", ownSnow: false },
  { suffix: "gem_seamless", id: "GemSeamless", name: "GEM", kind: "conventional", ownSnow: false },
  { suffix: "gfs_seamless", id: "GfsSeamless", name: "GFS", kind: "conventional", ownSnow: false },
  {
    suffix: "ecmwf_aifs025_single",
    id: "EcmwfAifs025Single",
    name: "AIFS",
    kind: "ai",
    ownSnow: false,
  },
] as const;

/**
 * About the API's split of the hour's water: for NBM, rain water is its rain and snow water the rest,
 * as in the API. For the others the API splits by temperature (ADR-0330); here snow water is the
 * sample's own snowfall over 7, so it matches the snowfall shown, and rain water the rest. Never below
 * 0; missing when a value it needs is missing.
 */
function splitWater(
  ownSnow: boolean,
  water: Value[],
  rain: Value[],
  snowfall: Value[],
): { snowWater: Value[]; rainWater: Value[] } {
  const snowWater: Value[] = [];
  const rainWater: Value[] = [];
  water.forEach((p, i) => {
    const other = ownSnow ? rain[i]! : snowfall[i]!;
    if (p === null || other === null) {
      snowWater.push(null);
      rainWater.push(null);
    } else if (ownSnow) {
      rainWater.push(other);
      snowWater.push(Math.max(0, p - other));
    } else {
      snowWater.push(other / 7);
      rainWater.push(Math.max(0, p - other / 7));
    }
  });
  return { snowWater, rainWater };
}

/**
 * Open-Meteo can pad a model past the end of its run with zeros. The
 * API marks those hours null (MEDI-73); the fixture does the same so it reads like the API.
 */
function lastHourWithData(series: Value[][]): number {
  const length = series[0]?.length ?? 0;
  for (let i = length - 1; i >= 0; i--) {
    if (series.some((s) => s[i] !== null && s[i] !== 0)) return i;
  }
  return -1;
}

/**
 * A model's daily values as the API builds them: totals over the model's hours, partial when some
 * hours of the day have no value.
 */
function dailyFrom(h: ApiHourlyModel, localTimes: string[], dates: string[]): ApiDailyModel {
  const days = dates.map((date) => {
    const hours = localTimes.flatMap((t, i) => (t.startsWith(date) ? [i] : []));
    const snow = hours.map((i) => h.snowfall[i]!).filter((v): v is number => v !== null);
    const present = (series: Value[]) =>
      hours.map((i) => series[i] ?? null).filter((v): v is number => v !== null);
    const temps = present(h.temperature);
    const gusts = present(h.windGust);
    return {
      partial: snow.length > 0 && snow.length < hours.length,
      snowfall: snow.length ? snow.reduce((a, b) => a + b, 0) : null,
      high: temps.length ? Math.max(...temps) : null,
      low: temps.length ? Math.min(...temps) : null,
      maxWindGust: gusts.length ? Math.max(...gusts) : null,
    };
  });
  return {
    model: h.model,
    partial: days.map((d) => d.partial),
    snowfall: days.map((d) => d.snowfall),
    high: days.map((d) => d.high),
    low: days.map((d) => d.low),
    maxWindGust: days.map((d) => d.maxWindGust),
  };
}

/**
 * Made-up weather codes for the sample's hours, which have none: heavy snow (75) when NBM has
 * 0.1 in or more, light snow (71) for less, else cloudy (3) by night and partly cloudy (2) by
 * day. Only the page's rules are tested on them.
 */
function sampleWeatherCodes(times: string[], nbm: ApiHourlyModel | undefined): Value[] {
  return times.map((t, i) => {
    const snow = nbm?.snowfall[i] ?? null;
    if (snow !== null && snow >= 0.1) return 75;
    if (snow !== null && snow > 0) return 71;
    const hour = Number(t.slice(11, 13));
    return hour >= 6 && hour < 18 ? 2 : 3;
  });
}

/**
 * Made-up point values for the sky and temperature charts (MEDI-303), which the sample has none
 * of, from NBM's snow, temperature and wind: cloudier, damper and less clear while it snows.
 * Only the page's rules are tested on them.
 */
function sampleSky(times: string[], nbm: ApiHourlyModel | undefined) {
  const at = (i: number) => {
    const snow = nbm?.snowfall[i] ?? null;
    const hour = Number(times[i]!.slice(11, 13));
    return { snowing: snow !== null && snow > 0, heavy: snow !== null && snow >= 0.1, hour };
  };
  const each = (pick: (h: ReturnType<typeof at>, i: number) => Value) =>
    times.map((_, i) => pick(at(i), i));
  return {
    apparentTemperature: each((_, i) => {
      const t = nbm?.temperature[i] ?? null;
      const wind = nbm?.windSpeed[i] ?? 0;
      return t === null ? null : t - 0.7 * (wind ?? 0);
    }),
    relativeHumidity: each((h) => (h.snowing ? 95 : 60)),
    precipitationProbability: each((h) => (h.snowing ? 80 : 10)),
    cloudCoverLow: each((h) => (h.snowing ? 90 : h.hour >= 6 && h.hour < 18 ? 20 : 50)),
    cloudCoverMid: each((h) => (h.snowing ? 80 : 40)),
    cloudCoverHigh: each((h) => (h.snowing ? 60 : 30)),
    visibility: each((h) => (h.heavy ? 2000 : h.snowing ? 8000 : 52800)),
  };
}

/**
 * Made-up freezing level for GFS (MEDI-303), which the sample doesn't have: the point's elevation
 * moved about 285 ft per °F the temperature is from 32°F. Only the page's rules are tested on it.
 */
function sampleFreezingLevel(temperature: Value[], elevation: number): Value[] {
  return temperature.map((t) => (t === null ? null : Math.max(0, elevation + (t - 32) * 285)));
}

/**
 * The forecast with one model's run ending after `lastHour`: its later hours are null and its daily
 * totals and partial days follow, as the API sends a model whose run stops early (MEDI-73).
 */
export function withRunEnding(
  forecast: ApiForecast,
  modelId: string,
  lastHour: number,
): ApiForecast {
  const localTimes = forecast.hourly.times.map((t) => t.slice(0, 16));
  const cut = (values: Value[]) => values.map((v, i) => (i > lastHour ? null : v));
  const hourlyModels = forecast.hourly.models.map((m) =>
    m.model === modelId
      ? {
          ...m,
          temperature: cut(m.temperature),
          precipitation: cut(m.precipitation),
          snowWater: cut(m.snowWater),
          rainWater: cut(m.rainWater),
          snowfall: cut(m.snowfall),
          windSpeed: cut(m.windSpeed),
          windGust: cut(m.windGust),
          windDirection: cut(m.windDirection),
          snowDepth: cut(m.snowDepth),
          ...(m.freezingLevel ? { freezingLevel: cut(m.freezingLevel) } : {}),
          ...(m.cloudCover ? { cloudCover: cut(m.cloudCover) } : {}),
        }
      : m,
  );
  const ended = hourlyModels.find((m) => m.model === modelId)!;
  return {
    ...forecast,
    hourly: { ...forecast.hourly, models: hourlyModels },
    daily: {
      ...forecast.daily,
      models: forecast.daily.models.map((m) =>
        m.model === modelId ? dailyFrom(ended, localTimes, forecast.daily.dates) : m,
      ),
    },
  };
}

/**
 * The forecast as the API sends it when a station fit is stored for the point (MEDI-357): each model
 * in `factors` has its factor and its hours times it. Snow is the raw snowfall times the factor, as
 * the API's is for every model but NBM and RRFS.
 */
export function withStationFit(
  forecast: ApiForecast,
  factors: Record<string, number>,
  stationName = "Mesa Lakes",
): ApiForecast {
  const times = (values: Value[], factor: number) =>
    values.map((v) => (v === null ? null : v * factor));
  return {
    ...forecast,
    adjustment: {
      status: "adjusted",
      reason: "",
      stationName,
      from: "2025-12-20",
      to: "2026-02-17",
      modelsWithoutFactor: forecast.models.map((m) => m.id).filter((id) => !(id in factors)),
    },
    hourly: {
      ...forecast.hourly,
      models: forecast.hourly.models.map((m) => {
        const factor = factors[m.model];
        if (factor === undefined) return m;
        return {
          ...m,
          adjustmentFactor: factor,
          adjustedPrecipitation: times(m.precipitation, factor),
          adjustedSnowfall: times(m.snowfall, factor),
        };
      }),
    },
  };
}

/** The forecast without the given models, as the API sends it when they have no value at all. */
export function withoutModels(forecast: ApiForecast, ...modelIds: string[]): ApiForecast {
  const keep = <T extends { model: string }>(models: T[]) =>
    models.filter((m) => !modelIds.includes(m.model));
  return {
    ...forecast,
    models: forecast.models.filter((m) => !modelIds.includes(m.id)),
    hourly: { ...forecast.hourly, models: keep(forecast.hourly.models) },
    daily: { ...forecast.daily, models: keep(forecast.daily.models) },
  };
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
    const precipitation = cut(get("precipitation"));
    const snowfall = cut(get("snowfall"));
    const { snowWater, rainWater } = splitWater(
      m.ownSnow,
      precipitation,
      cut(get("rain")),
      snowfall,
    );
    return {
      model: m.id,
      temperature: cut(temperature),
      precipitation,
      snowWater,
      rainWater,
      snowfall,
      windSpeed: cut(windSpeed),
      windGust: cut(get("wind_gusts_10m")),
      windDirection: cut(windDirection),
      snowDepth: cut(get("snow_depth")),
      // Made up (MEDI-661), since the sample has none: near full cloud while it snows, else half.
      cloudCover: snowfall.map((v) => (v === null ? null : v > 0 ? 95 : 45)),
      ...(m.id === "GfsSeamless"
        ? { freezingLevel: sampleFreezingLevel(cut(temperature), sample.point.elevationFeet) }
        : {}),
    };
  });

  const dailyModels = hourlyModels.map((h) => dailyFrom(h, localTimes, dates));

  return {
    point: {
      latitude: sample.point.latitude,
      longitude: sample.point.longitude,
      elevation: sample.point.elevationFeet,
      elevationSource: "usgs",
      name: sample.point.name,
      county: "Mesa County",
      state: "Colorado",
      country: "United States",
      countryCode: "us",
      timeZone: "America/Denver",
    },
    models: SAMPLE_MODELS.map((m) => ({
      id: m.id,
      name: m.name,
      primary: false,
      kind: m.kind,
      inConsensus: true,
    })),
    hourly: { times, models: hourlyModels },
    // Sunrise and sunset are made up too, a fixed 7:02 AM and 5:48 PM MST each day.
    daily: {
      dates,
      models: dailyModels,
      sunrise: dates.map((d) => `${d}T07:02:00-07:00`),
      sunset: dates.map((d) => `${d}T17:48:00-07:00`),
    },
    conditions: {
      weatherCode: sampleWeatherCodes(
        times,
        hourlyModels.find((h) => h.model === "NcepNbmConus"),
      ),
      ...sampleSky(
        times,
        hourlyModels.find((h) => h.model === "NcepNbmConus"),
      ),
    },
    fetchedAt: sample.asOf,
    source: {
      name: "Open-Meteo",
      url: "https://open-meteo.com/",
      licence: "CC BY 4.0",
      licenceUrl: "https://creativecommons.org/licenses/by/4.0/",
    },
  };
}

/**
 * Fourteen days from Monday 2026-12-28 for two models, each with 0.1″ of snow an hour. NBM runs all
 * 14 days; ECMWF stops at the end of day 10.
 */
export function sampleFourteenDays(): ApiForecast {
  const base = sampleForecast();
  const dates = Array.from({ length: 14 }, (_, d) => addDays("2026-12-28", d));
  const times = dates.flatMap((date) =>
    Array.from({ length: 24 }, (_, h) => `${date}T${String(h).padStart(2, "0")}:00:00-07:00`),
  );
  const stopAt = 10 * 24;
  const series = (v: number, ends: boolean): Value[] =>
    times.map((_, i) => (ends && i >= stopAt ? null : v));
  const model = (id: string, ends: boolean) => ({
    model: id,
    temperature: series(20, ends),
    precipitation: series(0.01, ends),
    snowWater: series(0.01, ends),
    rainWater: series(0, ends),
    snowfall: series(0.1, ends),
    windSpeed: series(5, ends),
    windGust: series(10, ends),
    windDirection: series(270, ends),
    snowDepth: series(2, ends),
  });
  const daily = (id: string, ends: boolean) => ({
    model: id,
    partial: dates.map(() => false),
    snowfall: dates.map((_, d) => (ends && d >= 10 ? null : 2.4)),
  });
  return {
    ...base,
    models: [
      { id: "NcepNbmConus", name: "NBM", primary: true, inConsensus: true },
      { id: "EcmwIfs", name: "ECMWF", primary: false, inConsensus: true },
    ],
    hourly: { times, models: [model("NcepNbmConus", false), model("EcmwIfs", true)] },
    daily: {
      dates,
      models: [daily("NcepNbmConus", false), daily("EcmwIfs", true)],
      sunrise: dates.map((d) => `${d}T07:20:00-07:00`),
      sunset: dates.map((d) => `${d}T16:50:00-07:00`),
    },
  };
}

/**
 * Made-up ensemble probabilities on the sample's hours, in the shape GET /weather/probabilities
 * returns. The sample has no ensemble data, so the percentiles are spread around the models'
 * lowest, middle and highest values; only the page's rules are tested on them, never the numbers.
 */
export function sampleProbabilities(forecast: ApiForecast = sampleForecast()): ApiProbabilities {
  const hourly = toHourly(forecast);
  const spreadOf = (low: number, middle: number, high: number, members = 103): ApiSpread => ({
    p10: low,
    p25: (low + middle) / 2,
    p50: middle,
    p75: (middle + high) / 2,
    p90: high,
    members,
  });
  const model = (
    id: string,
    name: string,
    members: number,
    kind?: ApiProbabilityModel["kind"],
  ): ApiProbabilityModel => ({
    id,
    name,
    ...(kind ? { kind } : {}),
    members,
    hourly: {
      snowTotal: hourly.snowTotal.map((s) =>
        s ? spreadOf(s.low, s.middle, s.high, members) : null,
      ),
      precipitationTotal: hourly.snowTotal.map((s) =>
        s ? spreadOf(s.low / 10, s.middle / 10, s.high / 10, members) : null,
      ),
      gust: hourly.gust.map((g) => (g === null ? null : spreadOf(g * 0.6, g, g * 1.5, members))),
      temperature: hourly.temperature.map((s) =>
        s ? spreadOf(s.low - 4, s.middle, s.high + 4, members) : null,
      ),
    },
    daily: forecast.daily.dates.map((date, d) => {
      const covered = d < forecast.daily.dates.length - 1;
      return {
        date,
        snow: [1, 6, 12].map((atLeast, k) => ({
          atLeast,
          chance: covered ? [80.6, 35.3, 0.2][k]! / (d + 1) : null,
          members: covered ? members : 0,
        })),
        snowfall: covered
          ? { p10: 0.5 / (d + 1), p50: 3 / (d + 1), p90: 8 / (d + 1), members }
          : null,
      };
    }),
  });
  return {
    times: forecast.hourly.times,
    dates: forecast.daily.dates,
    models: [
      model("GfsEnsemble", "GFS ensemble", 31, "conventional"),
      model("EcmwfEnsemble", "ECMWF ensemble", 51, "conventional"),
    ],
    combined: model("All", "All models", 82),
  };
}

/**
 * GET /weather/town-forecast as the API sends it for a point near Rogers Pass (MEDI-120): every
 * field the API has, in the shape of docs/features/town-forecast.md. The words are Environment
 * Canada's style, with a line break in the alert.
 */
export function sampleTownForecastBody() {
  return {
    note: "Town forecasts are valley forecasts for the named town, not the forecast for the point.",
    townForecast: {
      status: "ok",
      town: {
        id: "bc-65",
        name: "Revelstoke",
        region: "West Columbia",
        latitude: 51.0,
        longitude: -118.2,
        distanceKm: 51.5,
        issuedAt: "2026-02-19T22:00:00Z",
        url: "https://weather.gc.ca/en/location/index.html?coords=51.000,-118.200",
        periods: [
          {
            name: "Tonight",
            label: "Thursday night",
            text: "Snow. Amount 10 to 15 cm. Low minus 6.",
          },
          { name: "Friday", label: "Friday", text: "Snow at times heavy. High minus 2." },
        ],
      },
    },
    alerts: {
      status: "ok",
      items: [
        {
          type: "warning",
          name: "snowfall warning",
          text: "Heavy snowfall is expected.\n\nTotal snowfall: 30 to 40 cm.\n\n<b>Not HTML</b>",
          status: "issued",
          areas: ["Glacier National Park - Rogers Pass"],
          publishedAt: "2026-02-19T21:30:00Z",
          expiresAt: "2026-02-20T21:30:00Z",
          eventEndsAt: null,
        },
      ],
    },
    mountainWeatherForecast: {
      name: "Avalanche Canada Mountain Weather Forecast",
      url: "https://www.avalanche.ca/weather/forecast",
    },
    source: {
      credit: "Data Source: Environment and Climate Change Canada",
      licenceUrl: "https://eccc-msc.github.io/open-data/licence/readme_en",
    },
  };
}

const RATING_WORDS = ["low", "moderate", "considerable", "high", "extreme"];

/**
 * GET /avalanche/forecast as the API sends it for Grand Mesa (MEDI-101), built from the sample's
 * avalanche.org forecast: the shape of docs/features/avalanche-forecast.md. Current at the
 * sample's time, so `expired` is false.
 */
export function sampleAvalancheBody(sample: AvalancheSample = SAMPLE.avalanche) {
  const band = (level: number) =>
    level >= 1 && level <= 5
      ? { level, rating: RATING_WORDS[level - 1]! }
      : { level: null, rating: "noRating" };
  return {
    zone: {
      id: 2620,
      name: sample.zone,
      state: "CO",
      url: "https://avalanche.state.co.us/",
    },
    center: { ...sample.avalanche_center, city: "Boulder", state: "CO" },
    author: sample.author ?? "",
    issuedAt: sample.published_time,
    expiresAt: sample.expires_time,
    expired: false,
    kind: "forecast",
    linkOnly: false,
    overallDanger: null,
    danger: sample.danger.map((d) => ({
      day: d.valid_day === "current" ? "today" : d.valid_day,
      lower: band(d.lower),
      middle: band(d.middle),
      upper: band(d.upper),
    })),
    problems: sample.forecast_avalanche_problems.map((p) => {
      const sizes = p.size.map(Number);
      return {
        name: p.name,
        rank: p.rank,
        likelihood: p.likelihood,
        size: sizes.length ? { min: Math.min(...sizes), max: Math.max(...sizes) } : null,
        locations: p.location.map((loc) => {
          const [aspect, elevation] = loc.split(" ");
          return { aspect, elevation };
        }),
        discussion: p.discussion ?? "",
      };
    }),
    bottomLine: sample.bottom_line,
    discussion: sample.hazard_discussion ?? "",
    forecastUrl: "https://avalanche.state.co.us/?lat=39.11539&lng=-107.6584",
  };
}

/**
 * The API's answer for Rogers Pass from Avalanche Canada (MEDI-76), built from the shapes seen live on
 * 2026-12-26: one day mixes a rating, early season and a value Medi doesn't know.
 */
export function sampleCanadianAvalancheBody() {
  const band = (level: number | null, rating: string, display: string) => ({
    level,
    rating,
    display,
  });
  return {
    zone: {
      id: "a1b2c3",
      name: "Badshot-Battle-Central Selkirk-Esplanade-Glacier-Monashee-North Columbia-Whatshan",
      state: "",
      url: "https://avalanche.ca/forecasts/glacier",
    },
    center: { id: "parks-glacier", name: "Parks Canada", url: "", city: "", state: "" },
    author: "Parks Canada Avalanche Forecaster",
    issuedAt: "2026-12-26T00:00:00Z",
    expiresAt: "2026-12-27T00:00:00Z",
    expired: false,
    kind: "forecast",
    linkOnly: false,
    overallDanger: null,
    danger: [
      {
        day: "today",
        date: "2026-12-26",
        label: "Saturday",
        upper: band(3, "considerable", "3 - Considerable"),
        middle: band(null, "earlySeason", "Early Season"),
        lower: band(null, "unknown", "Spring"),
      },
      {
        day: "later",
        date: "2026-12-28",
        label: "Monday",
        upper: band(null, "noRating", "No Rating"),
        middle: band(1, "low", "1 - Low"),
        lower: band(1, "low", "1 - Low"),
      },
    ],
    problems: [
      {
        name: "Storm Slab",
        rank: 1,
        likelihood: null,
        likelihoodText: "Very likely to likely",
        size: { min: 1, max: 3.5 },
        locations: [{ aspect: "north", elevation: "upper" }],
        discussion: "<p>Expect storm slabs to be touchy.</p>",
      },
    ],
    bottomLine: "<p>Storm slabs are reactive.</p>",
    discussion: "",
    forecastUrl: "https://avalanche.ca/forecasts/glacier",
    source: { name: "Avalanche Canada", url: "https://avalanche.ca/" },
    bandNames: { upper: "Alpine", middle: "Treeline", lower: "Below Treeline" },
    confidence: "Moderate",
    travelAdvice: ["Avoid avalanche terrain."],
    summaries: [{ title: "Snowpack Summary", content: "<p>40 cm of new snow.</p>" }],
    notices: [
      { kind: "warning", content: "<p>A special public avalanche warning is in effect.</p>" },
    ],
    message: "",
    otherForecast: null,
  };
}
