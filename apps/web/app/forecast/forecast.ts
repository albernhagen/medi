// Domain for the forecast screen: turns the API's GET /weather/forecast answer into what the page
// draws (MEDI-88; first built on a sample by MEDI-54). Pure functions only: no React, no fetch, no
// clock. The page passes the time to judge age and expiry against, so tests stay fixed.

import { parseCoordinates, type Coordinates, type LookupInput } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";

/** A model's line style on the charts (design.md: Model colours); "other" for a model Medi doesn't know. */
export type ModelKey =
  "nbm" | "ecmwf" | "aifs" | "gfs" | "aigfs" | "gem" | "icon" | "rrfs" | "other";

/** How a model is made: a blend of others (NBM), physics (conventional) or machine-learned (ai). */
export type ModelKind = "blend" | "conventional" | "ai";

export interface ModelInfo {
  /** The API's model id, such as "NcepNbmConus". */
  id: string;
  name: string;
  /** Line style from design.md, one per model; "other" for a model Medi doesn't know. */
  key: ModelKey;
  /** How the model is made, for the key's groups. The API's, else Medi's own guess from the id. */
  kind: ModelKind;
  /**
   * False for a model left out of every low, middle and high across models (the shading, the
   * headline and the average row). It still has its own table row. False only for AIGFS.
   */
  inConsensus: boolean;
}

/** The eight models design.md gives a line style, by the API's model id. Any other is "other". */
const NAMED_MODELS: Record<string, ModelKey> = {
  NcepNbmConus: "nbm",
  EcmwIfs: "ecmwf",
  EcmwfAifs025Single: "aifs",
  GfsSeamless: "gfs",
  NcepAigfs025: "aigfs",
  GemSeamless: "gem",
  IconSeamless: "icon",
  NcepRrfsConus: "rrfs",
};

export function modelKey(id: string): ModelKey {
  return NAMED_MODELS[id] ?? "other";
}

const KINDS: readonly string[] = ["blend", "conventional", "ai"] satisfies ModelKind[];

/** The API's kind when it is one Medi knows, else a guess from the model, so every model has a chip. */
export function kindOf(sent: unknown, key: ModelKey): ModelKind {
  return typeof sent === "string" && KINDS.includes(sent) ? (sent as ModelKind) : guessKind(key);
}

/** A model's kind when an API from before MEDI-275 doesn't send one. */
export function guessKind(key: ModelKey): ModelKind {
  if (key === "nbm") return "blend";
  return key === "aifs" || key === "aigfs" ? "ai" : "conventional";
}

export type Value = number | null;

/** Where an hour's snow ratio came from: NBM's own, the models' temperature and the wind aloft, or the default. */
export type SnowRatioSource = "nbm" | "temperature" | "default";

export const SNOW_RATIO_SOURCES: readonly SnowRatioSource[] = ["nbm", "temperature", "default"];

// --- The API's answer (GET /weather/forecast), only the fields the page uses ---

export interface ApiHourlyModel {
  model: string;
  temperature: Value[];
  precipitation: Value[];
  /** The hour's water that fell as snow, in inches. */
  snowWater: Value[];
  /** The hour's water that fell as rain, in inches. */
  rainWater: Value[];
  snowfall: Value[];
  windSpeed: Value[];
  windGust: Value[];
  windDirection: Value[];
  /** Snow on the ground in feet: the model's estimate for its grid square, not a measurement. */
  snowDepth: Value[];
  /**
   * Height of the 0°C level in feet above sea level. Optional: a fake or an API from before it was
   * read may leave it out, and a model without it (AIGFS) sends nulls.
   */
  freezingLevel?: Value[];
  /**
   * Total cloud cover in percent, for the Light word (MEDI-661). Optional: a list that is missing or
   * can't be read is left out on its own, and the word is worked out without that model.
   */
  cloudCover?: Value[];
  /**
   * Adjusted water (MEDI-357): the factor from the station fit in `ApiForecast.adjustment`, the
   * hour's water times it, and the snow that adjusted water makes at the hour's snow ratio, in
   * inches. All three or none: only a model with a factor has them, and only when the adjustment's
   * status is "adjusted".
   */
  adjustmentFactor?: number;
  adjustedPrecipitation?: Value[];
  adjustedSnowfall?: Value[];
}

/** Whether the forecast's water was adjusted by a stored station fit, and why not. */
export type WaterAdjustmentStatus = "adjusted" | "no_fit" | "no_factor" | "unavailable";

export const WATER_ADJUSTMENT_STATUSES: readonly WaterAdjustmentStatus[] = [
  "adjusted",
  "no_fit",
  "no_factor",
  "unavailable",
];

/** The station fit behind the hourly models' adjusted values (MEDI-357). */
export interface ApiWaterAdjustment {
  status: WaterAdjustmentStatus;
  /** Why some or all models have no adjusted values; empty when every model with water has them. */
  reason: string;
  /** The station the factors were fitted against, and the fit window's first and last day. */
  stationName?: string;
  from?: string;
  to?: string;
  /** Models with water but no usable factor. */
  modelsWithoutFactor: string[];
}

export interface ApiDailyModel {
  model: string;
  /** True when the model has values for only some of the day's hours: its total is too low. */
  partial: boolean[];
  snowfall: Value[];
  /**
   * The day's high and low in °F and its highest gust in mph, from the model's hours (MEDI-275).
   * Optional: an API from before them leaves them out, and the day strip shows a dash.
   */
  high?: Value[];
  low?: Value[];
  maxWindGust?: Value[];
}

export interface ApiForecast {
  point: {
    latitude: number;
    longitude: number;
    /** Feet. */
    elevation: number;
    /**
     * Where the elevation came from: USGS, or Open-Meteo's 90 m elevation model when USGS failed. The
     * fallback is approximate: on steep ground it can be hundreds of feet off.
     */
    elevationSource: "usgs" | "open-meteo";
    name: string;
    county: string;
    state: string;
    country: string;
    countryCode: string;
    /** IANA time zone, such as "America/Denver". */
    timeZone: string;
  };
  /** The models with data, in the API's order. */
  models: {
    id: string;
    name: string;
    primary: boolean;
    kind?: ModelKind;
    /** Missing from an API before MEDI-275: every model counted then. */
    inConsensus?: boolean;
  }[];
  /**
   * Times are local to the point with their offset, such as "2026-02-19T00:00:00-07:00". snowRatio is
   * the inches of snow per inch of water the API used for each hour, and snowRatioSource where it came
   * from (ADR-0109). An API from before MEDI-327 sends no source; both are optional so it still reads.
   */
  hourly: {
    times: string[];
    models: ApiHourlyModel[];
    snowRatio?: Value[];
    snowRatioSource?: (SnowRatioSource | null)[];
  };
  /**
   * Dates are local to the point, such as "2026-02-19". Sunrise and sunset are the point's, one per
   * date, local with their offset ("2026-02-19T06:58:00-07:00"), null when Open-Meteo didn't send
   * them; both are missing from an API before MEDI-275.
   */
  daily: {
    dates: string[];
    models: ApiDailyModel[];
    sunrise?: (string | null)[];
    sunset?: (string | null)[];
  };
  /**
   * One value set for the point per hour, from Open-Meteo's best match rather than each model. Only
   * the WMO weather code (the day strip's sky word), the feels-like temperature in °F (the "Right
   * now" line, MEDI-299, and the temperature chart) and the sky chart's values (MEDI-303) are read.
   * Missing when the API didn't fetch them, or from an API before MEDI-275. Every series but the
   * weather code is optional: a bad one is dropped on its own.
   */
  conditions?: ApiConditions;
  /**
   * The station fit behind the adjusted water (MEDI-357). Missing from an older API, or when the API
   * sent one the client can't read: then no model keeps adjusted values either.
   */
  adjustment?: ApiWaterAdjustment;
  /**
   * Set when the answer is for another elevation of the place, worked out from the forecast at its
   * own (MEDI-348, MEDI-350): the place's own elevation in feet and the API's plain notes. Missing
   * for the place's own elevation.
   */
  derived?: { fromFeet: number; notes: string[] };
  /** When the data came from Open-Meteo (ISO, UTC), or null when the API didn't say. */
  fetchedAt: string | null;
  source: { name: string; url: string; licence: string; licenceUrl: string };
}

/**
 * The point's own values per hour (MEDI-303): cloud cover at low, middle and high levels, chance of
 * precipitation and relative humidity in percent, visibility in feet, feels-like in °F.
 */
export interface ApiConditions {
  weatherCode: Value[];
  apparentTemperature?: Value[];
  relativeHumidity?: Value[];
  precipitationProbability?: Value[];
  cloudCoverLow?: Value[];
  cloudCoverMid?: Value[];
  cloudCoverHigh?: Value[];
  visibility?: Value[];
}

// Why the forecast didn't come back. "not_covered": outside the US and Canada, nothing is broken.
// "daily_limit": the API has used its Open-Meteo calls for the day. "unavailable": anything else.
export type ForecastFailure = "not_covered" | "daily_limit" | "unavailable";

// "rate_limited" (MEDI-487) is apart from ForecastFailure: it carries when to try again, and the
// probabilities, which share ForecastFailure, never answer it.
export type ForecastResult =
  { ok: true; forecast: ApiForecast } | { ok: false; failure: ForecastFailure } | RateLimited;

/**
 * Port: where the forecast for a point comes from. lib/medi-api-client.ts is the adapter. With
 * `elevationFeet` the answer is for that elevation of the place (MEDI-350).
 */
export interface WeatherForecastSource {
  getWeatherForecast(
    coordinates: Coordinates,
    elevationFeet?: number | null,
  ): Promise<ForecastResult>;
}

export type ForecastState =
  | { status: "form"; input: LookupInput; errors: { latitude?: string; longitude?: string } }
  | { status: "failed"; input: LookupInput; failure: ForecastFailure }
  | {
      status: "failed";
      input: LookupInput;
      failure: "rate_limited";
      retryAfterSeconds: number | null;
    }
  | { status: "ready"; input: LookupInput; forecast: ApiForecast };

/**
 * What /forecast shows for the typed point: the form when there is no point or it doesn't parse
 * (the API is not called), else the forecast or why it didn't come back.
 */
export async function lookUpForecast(
  input: LookupInput,
  source: WeatherForecastSource,
  elevationFeet: number | null = null,
): Promise<ForecastState> {
  if (input.latitude.trim() === "" && input.longitude.trim() === "") {
    return { status: "form", input, errors: {} };
  }
  const parsed = parseCoordinates(input);
  if (!parsed.ok) return { status: "form", input, errors: parsed.errors };
  const result =
    elevationFeet === null
      ? await source.getWeatherForecast(parsed.coordinates)
      : await source.getWeatherForecast(parsed.coordinates, elevationFeet);
  if (result.ok) return { status: "ready", input, forecast: result.forecast };
  if (result.failure === "rate_limited") {
    const { retryAfterSeconds } = result;
    return { status: "failed", input, failure: "rate_limited", retryAfterSeconds };
  }
  return { status: "failed", input, failure: result.failure };
}

// --- The API's GET /weather/discussion answer ---

export interface ApiDiscussion {
  /** The NWS office, such as "GJT". */
  officeId: string;
  /** The office's place name, such as "Grand Junction". Empty when it isn't known. */
  officeName: string;
  productName: string;
  /** When the office issued it (ISO). */
  issuedAt: string;
  /** The whole product as NWS sent it, line breaks and spacing kept. */
  text: string;
  /** The original on forecast.weather.gov (https only). */
  url: string;
}

// "not_covered": NWS doesn't cover the point (Canada, elsewhere). "unavailable": anything else.
export type DiscussionFailure = "not_covered" | "unavailable";

export type DiscussionResult =
  { ok: true; discussion: ApiDiscussion } | { ok: false; failure: DiscussionFailure } | RateLimited;

/** Port: where the NWS discussion for a point comes from. lib/medi-api-client.ts is the adapter. */
export interface ForecastDiscussionSource {
  getForecastDiscussion(coordinates: Coordinates): Promise<DiscussionResult>;
}

/**
 * The discussion for the typed point, or null when the point is missing or doesn't parse (the API
 * is not called). Asked for on its own, so the forecast and the discussion each show without the
 * other.
 */
export async function lookUpDiscussion(
  input: LookupInput,
  source: ForecastDiscussionSource,
): Promise<DiscussionResult | null> {
  const parsed = parseCoordinates(input);
  return parsed.ok ? source.getForecastDiscussion(parsed.coordinates) : null;
}

/**
 * Whether the page has a discussion section, and what it shows. A US forecast always has one (the
 * text, or why it didn't load), since an NWS office writes one for every part of the US. With no forecast, or no country for the point, the section shows
 * only when the text came back, since the page can't tell a US point from another. Elsewhere there
 * is none.
 */
export function discussionShown(
  forecast: ForecastState,
  discussion: DiscussionResult | null,
): "text" | "failure" | "none" {
  if (discussion?.ok) return "text";
  if (forecast.status !== "ready" || forecast.forecast.point.countryCode.toUpperCase() !== "US") {
    return "none";
  }
  return "failure";
}

// --- What the page draws ---

/** One model's values for one hour. `null` means missing, never zero. */
export interface ModelHour {
  temperature: Value;
  snowfall: Value;
  /** All the hour's water in inches, rain included: the API's precipitation. */
  water: Value;
  snowWater: Value;
  rainWater: Value;
  wind: Value;
  gust: Value;
  direction: Value;
  /** Snow on the ground in inches: the model's estimate for its grid square, not a measurement. */
  snowDepth: Value;
  /** Height of the 0°C level in feet above sea level; null when the model doesn't give it. */
  freezingLevel: Value;
}

export interface ModelSeries extends ModelInfo {
  hours: ModelHour[];
  /** Running snow total in inches; null from the first hour the model has no snowfall value. */
  snowTotal: Value[];
}

export interface Spread {
  low: number;
  middle: number;
  high: number;
}

export interface HourlyForecast {
  /** Local times as the API sends them, such as "2026-02-19T00:00:00-07:00". */
  times: string[];
  models: ModelSeries[];
  snowTotal: (Spread | null)[];
  temperature: (Spread | null)[];
  /** Lowest to highest model snow depth, in inches. */
  snowDepth: (Spread | null)[];
  /** Average of the models' water in consensus, rain included, in inches. */
  water: Value[];
  /** Average of the models' snow water in consensus, in inches of water. */
  snowWater: Value[];
  rainWater: Value[];
  wind: Value[];
  gust: Value[];
  /** Degrees the wind blows from, averaged as a vector across models. */
  direction: Value[];
  /** Inches of snow per inch of water used for each hour; null when the API didn't say. */
  snowRatio: Value[];
  /** Where each hour's ratio came from; null when the API didn't say. */
  snowRatioSource: (SnowRatioSource | null)[];
  /**
   * The point's own values (MEDI-303), one per hour, null when the API didn't send them: feels-like
   * in °F, cloud cover at low, middle and high levels, chance of precipitation and humidity in
   * percent, and visibility in feet. They come from Open-Meteo's best match, not from each model.
   */
  feelsLike: Value[];
  cloudLow: Value[];
  cloudMid: Value[];
  cloudHigh: Value[];
  precipChance: Value[];
  humidity: Value[];
  visibility: Value[];
  /** Open-Meteo's WMO weather code for the point (MEDI-427): the weather row's thunder and fog. */
  weatherCode: Value[];
}

export interface SnowDay {
  date: string;
  dayName: string;
  /** Null when no model has a full day of data. */
  snow: Spread | null;
  /**
   * Each model's total for the day; null when the API marks the day partial or has no total. water
   * is the model's water over the same hours, rain included; null when any hour has no value.
   */
  byModel: { model: ModelInfo; total: Value; water: Value }[];
  highF: Value;
  lowF: Value;
}

function at(values: Value[] | undefined, i: number): Value {
  const v = values?.[i];
  return typeof v === "number" ? v : null;
}

/** The models that came back, each with its colour group. */
export function modelInfos(forecast: ApiForecast): ModelInfo[] {
  return forecast.models.map((m) => {
    const key = modelKey(m.id);
    return {
      id: m.id,
      name: m.name,
      key,
      kind: kindOf(m.kind, key),
      inConsensus: m.inConsensus !== false,
    };
  });
}

/** Feet to inches; missing stays missing, never 0. */
export function feetToInches(feet: Value): Value {
  return feet === null ? null : feet * 12;
}

export function toModelSeries(forecast: ApiForecast): ModelSeries[] {
  const length = forecast.hourly.times.length;
  return modelInfos(forecast).map((model) => {
    const data = forecast.hourly.models.find((m) => m.model === model.id);
    const hours = Array.from({ length }, (_, i): ModelHour => {
      // The API splits the water into snow and rain (ADR-0123): showers are no longer added as
      // rain, since some models count convective snow as showers.
      return {
        temperature: at(data?.temperature, i),
        snowfall: at(data?.snowfall, i),
        water: at(data?.precipitation, i),
        snowWater: at(data?.snowWater, i),
        rainWater: at(data?.rainWater, i),
        wind: at(data?.windSpeed, i),
        gust: at(data?.windGust, i),
        direction: at(data?.windDirection, i),
        snowDepth: feetToInches(at(data?.snowDepth, i)),
        freezingLevel: at(data?.freezingLevel, i),
      };
    });
    let running: Value = 0;
    const snowTotal = hours.map((h) => {
      running = running === null || h.snowfall === null ? null : running + h.snowfall;
      return running;
    });
    return { ...model, hours, snowTotal };
  });
}

export function median(values: number[]): number {
  const sorted = [...values].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  return sorted.length % 2 === 1 ? sorted[mid]! : (sorted[mid - 1]! + sorted[mid]!) / 2;
}

/** Plain average. values must not be empty. */
export function mean(values: number[]): number {
  return values.reduce((sum, v) => sum + v, 0) / values.length;
}

/**
 * Low, middle and high of the values that are present; null when none are. The middle is the
 * median, or the average for precipitation, snowfall and snow water (MEDI-334): their values are
 * skewed, and the average tracks storms better. The low and high are the lowest and highest value.
 */
export function spread(
  values: Value[],
  combine: (values: number[]) => number = median,
): Spread | null {
  const present = values.filter((v): v is number => v !== null);
  if (present.length === 0) return null;
  return { low: Math.min(...present), middle: combine(present), high: Math.max(...present) };
}

/** Average of compass directions as unit vectors, so 350° and 10° give 0°, not 180°. */
export function meanDirection(degrees: Value[]): Value {
  const present = degrees.filter((v): v is number => v !== null);
  if (present.length === 0) return null;
  let x = 0;
  let y = 0;
  for (const d of present) {
    x += Math.sin((d * Math.PI) / 180);
    y += Math.cos((d * Math.PI) / 180);
  }
  if (Math.abs(x) < 1e-9 && Math.abs(y) < 1e-9) return null;
  return ((((Math.atan2(x, y) * 180) / Math.PI) % 360) + 360) % 360;
}

/**
 * Every model's series, and the low, middle and high across the models in consensus only: a model
 * left out (AIGFS) keeps its own series but never moves the shading or the middle.
 */
export function toHourly(forecast: ApiForecast): HourlyForecast {
  const models = toModelSeries(forecast);
  const consensus = models.filter((m) => m.inConsensus);
  const times = forecast.hourly.times;
  const each = (i: number, pick: (h: ModelHour) => Value) =>
    consensus.map((m) => pick(m.hours[i]!));
  const middle = (values: Value[]) => spread(values)?.middle ?? null;
  const average = (values: Value[]) => spread(values, mean)?.middle ?? null;
  return {
    times,
    models,
    ...shadingOver(times.length, consensus),
    water: times.map((_, i) => average(each(i, (h) => h.water))),
    snowWater: times.map((_, i) => average(each(i, (h) => h.snowWater))),
    rainWater: times.map((_, i) => average(each(i, (h) => h.rainWater))),
    wind: times.map((_, i) => middle(each(i, (h) => h.wind))),
    gust: times.map((_, i) => middle(each(i, (h) => h.gust))),
    direction: times.map((_, i) => meanDirection(each(i, (h) => h.direction))),
    snowRatio: times.map((_, i) => at(forecast.hourly.snowRatio, i)),
    snowRatioSource: times.map((_, i) => forecast.hourly.snowRatioSource?.[i] ?? null),
    ...pointSeries(forecast),
  };
}

/** The point's own series the sky, temperature and weather rows read (MEDI-303, MEDI-427). */
type PointSeries = Pick<
  HourlyForecast,
  | "feelsLike"
  | "cloudLow"
  | "cloudMid"
  | "cloudHigh"
  | "precipChance"
  | "humidity"
  | "visibility"
  | "weatherCode"
>;

const POINT_SERIES: readonly (keyof PointSeries)[] = [
  "feelsLike",
  "cloudLow",
  "cloudMid",
  "cloudHigh",
  "precipChance",
  "humidity",
  "visibility",
  "weatherCode",
];

function pointSeries(forecast: ApiForecast): PointSeries {
  const c = forecast.conditions;
  const each = (values: Value[] | undefined) => forecast.hourly.times.map((_, i) => at(values, i));
  return {
    feelsLike: each(c?.apparentTemperature),
    cloudLow: each(c?.cloudCoverLow),
    cloudMid: each(c?.cloudCoverMid),
    cloudHigh: each(c?.cloudCoverHigh),
    precipChance: each(c?.precipitationProbability),
    humidity: each(c?.relativeHumidity),
    visibility: each(c?.visibility),
    weatherCode: each(c?.weatherCode),
  };
}

/** The low, middle and high the lines' shading draws, across the given models. */
function shadingOver(
  hours: number,
  models: ModelSeries[],
): Pick<HourlyForecast, "snowTotal" | "temperature" | "snowDepth"> {
  const each = (i: number, pick: (h: ModelHour) => Value) => models.map((m) => pick(m.hours[i]!));
  const range = Array.from({ length: hours }, (_, i) => i);
  return {
    snowTotal: range.map((i) =>
      spread(
        models.map((m) => m.snowTotal[i] ?? null),
        mean,
      ),
    ),
    temperature: range.map((i) => spread(each(i, (h) => h.temperature))),
    snowDepth: range.map((i) => spread(each(i, (h) => h.snowDepth))),
  };
}

/**
 * The forecast with only the models whose lines are on (MEDI-294). The snow total, temperature and
 * snow depth shading, and the snow total's middle, follow those lines, still from models in
 * consensus only. Water and wind are one middle line with no model lines, so they keep every model.
 */
export function showOnly(hourly: HourlyForecast, hidden: ReadonlySet<string>): HourlyForecast {
  if (hidden.size === 0) return hourly;
  const models = hourly.models.filter((m) => !hidden.has(m.id));
  return {
    ...hourly,
    models,
    ...shadingOver(
      hourly.times.length,
      models.filter((m) => m.inConsensus),
    ),
  };
}

/** The first `hours` hours of a forecast, every series cut to match. */
export function firstHours(hourly: HourlyForecast, hours: number): HourlyForecast {
  return {
    times: hourly.times.slice(0, hours),
    models: hourly.models.map((m) => ({
      ...m,
      hours: m.hours.slice(0, hours),
      snowTotal: m.snowTotal.slice(0, hours),
    })),
    snowTotal: hourly.snowTotal.slice(0, hours),
    temperature: hourly.temperature.slice(0, hours),
    snowDepth: hourly.snowDepth.slice(0, hours),
    water: hourly.water.slice(0, hours),
    snowWater: hourly.snowWater.slice(0, hours),
    rainWater: hourly.rainWater.slice(0, hours),
    wind: hourly.wind.slice(0, hours),
    gust: hourly.gust.slice(0, hours),
    direction: hourly.direction.slice(0, hours),
    snowRatio: hourly.snowRatio.slice(0, hours),
    snowRatioSource: hourly.snowRatioSource.slice(0, hours),
    ...(Object.fromEntries(
      POINT_SERIES.map((key) => [key, hourly[key].slice(0, hours)]),
    ) as PointSeries),
  };
}

/** How many of the first hours fall on the given dates: the hours up to the first one past them. */
export function hoursOn(times: string[], dates: string[]): number {
  const wanted = new Set(dates);
  const past = times.findIndex((t) => !wanted.has(t.slice(0, 10)));
  return past < 0 ? times.length : past;
}

const DAY_NAMES = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

/** "2026-02-20" is a Friday. Read in UTC so the server's time zone can't shift the day. */
export function dayName(date: string): string {
  return DAY_NAMES[new Date(`${date}T00:00:00Z`).getUTCDay()]!;
}

/**
 * One entry per date the API returned. Each model's total is the API's daily snowfall, or null
 * (a dash) when the API marks the day partial for that model: a partial sum is too low to show.
 * The high and low are the highest and lowest middle temperature of the day's hours.
 */
export function toSnowDays(forecast: ApiForecast, hourly: HourlyForecast): SnowDay[] {
  const models = modelInfos(forecast);
  return forecast.daily.dates.map((date, d) => {
    const hours = hourly.times.flatMap((t, i) => (t.startsWith(date) ? [i] : []));
    const byModel = models.map((model) => {
      const data = forecast.daily.models.find((m) => m.model === model.id);
      const total = data === undefined || data.partial[d] === true ? null : at(data.snowfall, d);
      const series = hourly.models.find((m) => m.id === model.id);
      return { model, total, water: series ? waterOver(series, hours) : null };
    });
    const middles = hourly.times
      .map((t, i) => (t.startsWith(date) ? hourly.temperature[i]?.middle : undefined))
      .filter((v): v is number => v !== undefined);
    return {
      date,
      dayName: dayName(date),
      snow: spread(
        byModel.filter((b) => b.model.inConsensus).map((b) => b.total),
        mean,
      ),
      byModel,
      highF: middles.length ? Math.max(...middles) : null,
      lowF: middles.length ? Math.min(...middles) : null,
    };
  });
}

/**
 * A model's water over the given hours: all of it, rain included, or the part `kind` names. Null,
 * never 0, when there are no hours or any hour has no value: a sum with a gap is too low to show.
 */
export function waterOver(
  series: ModelSeries,
  hours: number[],
  kind: "water" | "snowWater" | "rainWater" = "water",
): Value {
  if (hours.length === 0) return null;
  let total = 0;
  for (const i of hours) {
    const w = series.hours[i]?.[kind] ?? null;
    if (w === null) return null;
    total += w;
  }
  return total;
}

export function inches(value: number): string {
  return value.toFixed(1);
}

/** True when the spread rounds to nothing: the day says "No snow". */
export function isNoSnow(snow: Spread | null): boolean {
  return snow === null || Number(inches(snow.high)) === 0;
}

/** "NBM", "NBM and GFS", "NBM, GEM and GFS". */
export function listWords(names: string[]): string {
  if (names.length <= 1) return names[0] ?? "";
  return `${names.slice(0, -1).join(", ")} and ${names.at(-1)}`;
}

/** The key's note on the shading, built from the models that came back, never a fixed count. */
export function shadingText(names: string[]): string {
  if (names.length === 0) return "";
  if (names.length === 1) return `Shading and dotted line: ${names[0]} only.`;
  return `Shading: lowest to highest of ${listWords(names)}. Dotted line: their middle.`;
}

/**
 * How long the API reuses a forecast before asking Open-Meteo again (MEDI_OPENMETEO_CACHETTL's default,
 * ADR-0115). A forecast younger than this is normal, not old.
 */
export const FORECAST_CACHE_HOURS = 3;

/**
 * Whether the data is old enough to say when it was fetched: over the normal cache time before
 * `now`. Unknown age (no fetch time) is not called old, because there is nothing honest to show.
 */
export function isStale(fetchedAt: string | null, now: Date): boolean {
  if (fetchedAt === null) return false;
  const fetched = Date.parse(fetchedAt);
  return (
    Number.isFinite(fetched) && now.getTime() - fetched > FORECAST_CACHE_HOURS * 60 * 60 * 1000
  );
}

// --- NWS discussion ---

export interface DiscussionSection {
  /** "Short term". */
  title: string;
  /** The period the heading gives, such as "through Friday night", or null. */
  period: string | null;
  /** "Issued at 125 PM MST Thu Feb 19 2026", as the office wrote it, or null. */
  issued: string | null;
  /** The text word for word, block by block, in the office's order. */
  blocks: DiscussionBlock[];
}

/**
 * One block of a section. "paragraph": the office's hard line wraps joined. "lines": the line
 * breaks and indents kept, for the list of watches and warnings. "table": the line breaks and
 * column spacing kept, for a block whose rows line up in columns.
 */
export interface DiscussionBlock {
  kind: "paragraph" | "lines" | "table";
  /** For "lines" and "table", the lines joined with "\n", each without its trailing spaces. */
  text: string;
}

const PROPER = /\b(mon|tues|wednes|thurs|fri|satur|sun)day\b/g;

/**
 * "THROUGH FRIDAY NIGHT" reads "through Friday night". Words with digits, words the office already
 * wrote in lower case, TAFS, AM and PM stay as sent.
 */
function lowerHeading(words: string): string {
  return words
    .split(" ")
    .map((w) => (/[\da-z]|^TAFS?$|^[AP]M\b/.test(w) ? w : w.toLowerCase()))
    .join(" ")
    .replace(PROPER, (day) => day.charAt(0).toUpperCase() + day.slice(1));
}

/** The lines above the first heading that only identify the product. The page shows them itself. */
const PRODUCT_HEADER =
  /^(\d{3}|[A-Z]{4}\d{2} [A-Z]{4} \d{6}.*|AFD[A-Z0-9]{3}|Area Forecast Discussion.*|National Weather Service .*|\d{3,4} [AP]M .*)?\s*$/;

/** Joins hard-wrapped lines. A word split at its own hyphen, "south-" then "facing", closes up. */
function joinLines(lines: string[]): string {
  return lines
    .map((line) => line.trim())
    .reduce((text, line) => (/[a-z]-$/i.test(text) ? text + line : `${text} ${line}`), "")
    .replace(/\s+/g, " ")
    .trim();
}

function toParagraphs(lines: string[]): string[] {
  const out: string[] = [];
  let open: string[] = [];
  const close = () => {
    const text = joinLines(open);
    if (text) out.push(text);
    open = [];
  };
  for (const line of lines) {
    // A blank line, a bullet, or a new state or zone entry in the list of advisories.
    const starts = /^\s*- /.test(line) || /^[A-Z]{2}\.\.\./.test(line);
    const entry = /^ {5}\S/.test(line) && /\.\s*$/.test(open.at(-1) ?? "");
    if (line.trim() === "" || starts || entry) close();
    open.push(line.replace(/^\s*- /, ""));
  }
  close();
  return out;
}

/**
 * A row of a table: a bar between cells ("BOS: 65F (1889) | 49F (2015)"), or at least two gaps of
 * two or more spaces between values ("PDT  47  32  50  35 /  10   0 100  20"). A gap right after
 * a full stop, colon or comma doesn't count: some offices put two spaces between sentences.
 */
function isRow(line: string): boolean {
  const text = line.trim();
  if (/\S \| \S/.test(text)) return true;
  return (text.match(/[^\s.!?:;,] {2,}(?=\S)/g) ?? []).length >= 2;
}

/** At least two rows, with every line a row except perhaps a title line on top. */
function isTable(lines: string[]): boolean {
  const rows = lines.filter(isRow).length;
  return rows >= 2 && lines.slice(1).every(isRow);
}

/** The lines as sent, without trailing spaces. */
function keptLines(lines: string[]): string {
  return lines.map((line) => line.trimEnd()).join("\n");
}

/**
 * Splits a section at its blank lines. A block that is a table keeps its rows and columns; in the
 * watches and warnings section, a block that lists states ("WA...High Wind Watch") keeps its line
 * breaks. Every other block becomes paragraphs.
 */
function toBlocks(lines: string[], warnings: boolean): DiscussionBlock[] {
  const out: DiscussionBlock[] = [];
  let open: string[] = [];
  const close = () => {
    if (open.length === 0) return;
    if (isTable(open)) out.push({ kind: "table", text: keptLines(open) });
    else if (warnings && open.some((line) => /^[A-Z]{2}\.\.\./.test(line))) {
      out.push({ kind: "lines", text: keptLines(open) });
    } else {
      for (const text of toParagraphs(open)) out.push({ kind: "paragraph", text });
    }
    open = [];
  };
  for (const line of lines) {
    if (line.trim() === "") close();
    else open.push(line);
  }
  close();
  return out;
}

/** Splits ".SHORT TERM /THROUGH FRIDAY NIGHT/..." or ".DISCUSSION, Issued 917 PM..." into its parts. */
function parseHeading(heading: string) {
  const [, rest = heading, issued = null] = /^(.*?),?\s+(Issued .*)$/i.exec(heading) ?? [];
  const [, name = rest, period = null] = /^(.*?)\s+\/(.*)\/$/.exec(rest) ?? [];
  const title = lowerHeading(name.replace(/^[A-Z]{3} (?=WATCHES)/i, "")).replaceAll("/", ", ");
  return {
    title: title.charAt(0).toUpperCase() + title.slice(1),
    period: period === null ? null : lowerHeading(period),
    issued,
  };
}

/** Every section of an Area Forecast Discussion, in order, with any text above the first heading. */
export function discussionSections(productText: string): DiscussionSection[] {
  const all = productText.split(/\r?\n/);
  const end = all.findIndex((line) => line.trim() === "$$");
  const body = end < 0 ? all : all.slice(0, end);
  const names = end < 0 ? [] : all.slice(end).filter((l) => !/^\s*(\$\$)?\s*$/.test(l));

  const intro: string[] = [];
  const sections: { heading: string; lines: string[] }[] = [];
  for (const line of body) {
    const heading = /^\.([A-Za-z].*?)\.\.\.(.*)$/.exec(line);
    if (heading) sections.push({ heading: heading[1]!, lines: [heading[2]!] });
    else if (line.trim() === "&&") continue;
    else if (sections.length > 0) sections.at(-1)!.lines.push(line);
    else if (!PRODUCT_HEADER.test(line) || intro.length > 0) intro.push(line);
  }

  const parsed = sections.map(({ heading, lines }) => {
    const parts = parseHeading(heading);
    const at = lines.findIndex((l) => l.trim() !== "");
    const first = at >= 0 && /^Issued at /i.test(lines[at]!.trim()) ? lines[at]!.trim() : null;
    return {
      ...parts,
      issued: parts.issued ?? first,
      blocks: toBlocks(
        first && !parts.issued ? lines.slice(at + 1) : lines,
        /warnings/i.test(parts.title),
      ),
    };
  });
  const plain = (title: string, blocks: DiscussionBlock[]) =>
    blocks.length > 0 ? [{ title, period: null, issued: null, blocks }] : [];
  return [
    ...plain("Discussion", toBlocks(intro, false)),
    ...parsed,
    ...plain(
      "Forecasters",
      names.map((n) => ({ kind: "paragraph", text: n.trim() })),
    ),
  ];
}
