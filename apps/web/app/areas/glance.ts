// Each saved area's glance (MEDI-135, MEDI-293): the API's GET /areas/{id}/glance, with the snow,
// wind, temperature and avalanche danger the Areas page's comparison table shows (compare.ts,
// MEDI-318). Pure functions only: no React, no fetch, no clock.

import { noNewSince } from "../../lib/no-new-forecast";
import { daysSince, isOver } from "../../lib/kept-pages";
import type { RateLimited } from "../../lib/rate-limit";

/** One value across the models. */
export interface ApiLikelyRange {
  /** The models' average: the main number. */
  average: number;
  /** The 25% to 75% range across the models; null when the API's was missing or malformed. */
  likely: { low: number; high: number } | null;
}

/** The models' snow over a window, in inches (MEDI-636). */
export interface ApiSnowRange extends ApiLikelyRange {
  /** The models are far apart: the highest is at least twice the lowest and 4 inches above it. */
  modelsSplit: boolean;
}

/** One day's danger by elevation band: 1 to 5, or null for a band with no rating. */
export interface ApiBandDangers {
  above: number | null;
  near: number | null;
  below: number | null;
}

/** The nearest SNOTEL station's latest measured snow. */
export interface ApiGlanceStation {
  name: string;
  distanceMiles: number;
  /** The station's day the readings are from, YYYY-MM-DD. */
  date: string;
  newSnow24hInches: number | null;
  depthInches: number | null;
}

/** A day's sky words, the forecast page's day cards' own. */
export const SKY_WORDS = ["Snow", "Rain", "Cloudy", "Partly cloudy", "Sunny"] as const;
export type SkyWord = (typeof SKY_WORDS)[number];

/** A day's strongest gust, in mph. */
export interface ApiDayGust extends ApiLikelyRange {
  /** The hour of the day it peaks, 0 to 23, on the area's clock; null when the API's time was odd. */
  peakHour: number | null;
  /** Where the wind comes from then, in degrees; null when the models give or agree on none. */
  windFromDeg: number | null;
}

/**
 * One day of weather and wind (MEDI-640). Null is a value no model has. The temperatures and sky are for
 * the area's default elevation; wind and freezing level are the same at every elevation.
 */
export interface ApiGlanceDay {
  /** YYYY-MM-DD on the area's calendar; "" when the API's was odd. */
  date: string;
  highF: ApiLikelyRange | null;
  lowF: ApiLikelyRange | null;
  sky: SkyWord | null;
  gust: ApiDayGust | null;
  /** The daytime's average wind. */
  windMph: ApiLikelyRange | null;
  /** The highest daytime freezing level, in feet above sea level. */
  freezingFt: ApiLikelyRange | null;
}

/** The weather part of the API's answer. Only "ok" has values. */
export interface ApiGlanceWeather {
  status: "ok" | "daily_limit" | "not_covered" | "failed";
  /** Today's snowfall in inches across the models with the whole day; null when none has it. */
  snow: { low: number; middle: number; high: number } | null;
  noSnow: boolean;
  modelsDisagree: boolean;
  gustMph: number | null;
  /** Snow from the current hour at the area's default elevation; null when no model covers the whole window. */
  next24h: ApiSnowRange | null;
  next3d: ApiSnowRange | null;
  next7d: ApiSnowRange | null;
  /** Today, tomorrow and the day after, in that order; empty when the API sends none. */
  days: ApiGlanceDay[];
  /** The area's time zone, which today and tomorrow go by; missing when the API sends none. */
  timeZone?: string;
}

export const AVALANCHE_STATUSES = [
  "rated",
  "no_rating",
  "early_season",
  "summary",
  "expired",
  "link_only",
  "no_zone",
  "off_season",
  "no_forecast",
  "failed",
] as const;

export type GlanceAvalancheStatus = (typeof AVALANCHE_STATUSES)[number];

/** The avalanche part: the highest danger of the forecast's first rated day. */
export interface ApiGlanceAvalanche {
  status: GlanceAvalancheStatus;
  /** 1 to 5 for "rated", and for "link_only" when the zone has a map rating; else null. */
  level: number | null;
  /** "today", "tomorrow" or "later"; "" when there is no rated day. */
  day: string;
  /** The center's name for the day, such as "Saturday", or its date; "" when it gave neither. */
  dayName: string;
  /** The avalanche center's name; "" when no forecast came back. */
  center: string;
  /** Whether an avalanche warning is in effect; the forecast page has its text. */
  warning: boolean;
  /** An avalanche watch or special bulletin in effect, when no warning is; else null or missing. */
  bulletin?: "watch" | "special" | null;
  /** The center's short name, such as "CAIC"; "" when no forecast came back. */
  centerShortName: string;
  /** Each day's danger by band; null when the forecast has no such day or no ratings. */
  today: ApiBandDangers | null;
  tomorrow: ApiBandDangers | null;
  /** The forecast's avalanche problem names, primary first. */
  problems: string[];
  /** The day the center published the forecast, YYYY-MM-DD in the area's time zone; "" when unknown. */
  issuedDate: string;
  /** When the forecast stops being valid, ISO 8601; null or missing when the center doesn't say. */
  expiresAt?: string | null;
  /**
   * The time zone its today and tomorrow go by, sent whether or not the weather loaded; "" or missing
   * when there is no forecast or the API sends none.
   */
  timeZone?: string;
}

export interface ApiGlance {
  /** The area's elevation in feet; null when its point couldn't be looked up. */
  elevationFeet: number | null;
  weather: ApiGlanceWeather;
  avalanche: ApiGlanceAvalanche;
  /** The nearest SNOTEL station with a recent reading; null when there is none. */
  station: ApiGlanceStation | null;
  /**
   * The snow ranges at each elevation the area follows, the place's own first (MEDI-350). The API
   * works the others out from the same stored forecast, with no Open-Meteo call. One is the default,
   * the elevation `weather` is for (MEDI-652). Empty or missing when the weather has no numbers, or
   * from an API before MEDI-350.
   */
  elevations?: ApiGlanceElevation[];
  /**
   * The snow water now against normal at the nearest station with a normal (MEDI-475). Null when no
   * station is in range or the source failed; missing from an API before MEDI-475.
   */
  snowpack?: ApiGlanceSnowpack | null;
  /**
   * Why there is no snowpack (MEDI-816): "no_station" when no station within 50 miles has a normal,
   * "failed" when it didn't load; "ok" with one. Null or missing from an API that doesn't say.
   */
  snowpackStatus?: "ok" | "no_station" | "failed" | null;
  /** Why the next 3 days are good snow (MEDI-636); null or missing when they aren't. */
  goodSnow?: { reason: string } | null;
  /** The first rain or thaw at the area in the next 3 days, in a few words; null or missing for none. */
  thawNote?: { text: string } | null;
  /** The higher of today's and tomorrow's avalanche danger, 1 to 5; null or missing when neither is known. */
  rowDanger?: number | null;
}

/** The snowpack part: the station's water now against its normal, in inches. */
export interface ApiGlanceSnowpack {
  /** Water over normal, a whole number; null when the normal is too small to compare. */
  percentOfNormal: number | null;
  /** "too_early" when the percent is null because the normal is under 1 inch; else null. */
  percentReason: string | null;
  waterInches: number;
  normalInches: number;
  percentOfPeak: number | null;
  /** The station's day the numbers are from, YYYY-MM-DD. */
  date: string;
  stationName: string;
  distanceMiles: number;
  /** The station network's credit; attribution is the licence's statement, or "". */
  source: { name: string; url: string; attribution: string };
}

/** One followed elevation's snow ranges. */
export interface ApiGlanceElevation {
  label: string;
  feet: number;
  /** True for the one the main row shows; on none from an API before MEDI-652, which means the first. */
  default?: boolean;
  next24h: ApiSnowRange | null;
  next3d: ApiSnowRange | null;
  next7d: ApiSnowRange | null;
}

/** The glance, or nothing when the API couldn't be read for this area. */
export type GlanceResult = { ok: true; glance: ApiGlance } | { ok: false } | RateLimited;

/** Port: the API's GET /areas/{id}/glance, for the session's user. lib/medi-api-client.ts is the adapter. */
export interface GlanceSource {
  getAreaGlance(id: string): Promise<GlanceResult>;
}

/** The danger scale's words, level 1 first. */
export const DANGER_WORDS = ["Low", "Moderate", "Considerable", "High", "Extreme"];

/** A level on the danger scale, or null for anything else. */
function rated(level: number | null): number | null {
  return level !== null && Number.isInteger(level) && level >= 1 && level <= 5 ? level : null;
}

/** The avalanche line: words before the rating, the rating ("3 Considerable") with its colour, words after. */
export interface DangerLine {
  /** Set only for a rating on the scale: the danger colour shows only then, beside its number and word. */
  level: number | null;
  /** "Danger for Saturday", "Whole zone", or the whole sentence when there is no rating. */
  lead: string;
  /** "3 Considerable", or "" when there is no rating. */
  rating: string;
  /** Text after the rating, such as "Details on the center's site"; often "". */
  tail: string;
}

/**
 * The avalanche line. "No rating", "early season" and every answer without a rating are words in
 * quiet text, never a level or a colour (design.md, Avalanche danger and States).
 */
export function dangerLine(avalanche: ApiGlanceAvalanche): DangerLine {
  const sentence = (lead: string): DangerLine => ({ level: null, lead, rating: "", tail: "" });
  const level = rated(avalanche.level);
  const rating = level === null ? "" : `${level} ${DANGER_WORDS[level - 1]}`;
  switch (avalanche.status) {
    case "rated": {
      if (level === null) return sentence("Avalanche danger: No rating");
      // A day with no name is counted from the forecast's own day, not from today: an evening
      // forecast already covers tomorrow. The forecast page uses the same words.
      const name = avalanche.dayName.trim();
      const lead = name
        ? `Danger for ${name}`
        : avalanche.day === "tomorrow"
          ? "Danger on the next forecast day"
          : "Danger on the forecast day";
      return { level, lead, rating, tail: "" };
    }
    case "link_only":
      return level === null
        ? sentence("The avalanche forecast is on the center's site.")
        : { level, lead: "Whole zone", rating, tail: "Details on the center's site." };
    case "no_rating":
      return sentence("Avalanche danger: No rating");
    case "early_season":
      return sentence("Avalanche danger: Early season");
    case "summary":
      return sentence("The avalanche center published a summary with no danger rating.");
    case "expired":
      return sentence(`${noNewSince(avalanche.issuedDate)}.`);
    case "off_season":
      return sentence("The avalanche center is off-season.");
    case "no_zone":
      return sentence("No avalanche forecast covers this area.");
    case "no_forecast":
      return sentence("No avalanche forecast is published here today.");
    default:
      return sentence("The avalanche forecast didn't load.");
  }
}

/** The answers that come from a forecast with a valid time, whether or not it has ratings. */
const DATED: ReadonlySet<GlanceAvalancheStatus> = new Set([
  "rated",
  "no_rating",
  "early_season",
  "summary",
  "link_only",
]);

/**
 * A glance `days` midnights after it was loaded: what was tomorrow is today, and nobody has rated the
 * day after. Fewer than 0 is a clock that was set back, so Medi can't tell which day is which.
 */
function daysLater(glance: ApiGlance, days: number): ApiGlance {
  const { avalanche, weather } = glance;
  const today = days === 1 ? avalanche.tomorrow : null;
  const bands = today ? [today.above, today.near, today.below] : [];
  const highest = Math.max(0, ...bands.map((level) => rated(level) ?? 0)) || null;
  return {
    ...glance,
    weather: { ...weather, days: days > 0 ? weather.days.slice(days) : [] },
    avalanche: {
      ...avalanche,
      today,
      tomorrow: null,
      problems: highest === null ? [] : avalanche.problems,
      // The first rated day has changed too. A map's rating for the whole zone names no day.
      ...(avalanche.status === "rated"
        ? {
            status: highest === null ? ("no_rating" as const) : ("rated" as const),
            level: highest,
            day: highest === null ? "" : "today",
            dayName: "",
          }
        : {}),
    },
    rowDanger: highest,
    // It needs both days' danger, and the new tomorrow's isn't known.
    goodSnow: null,
  };
}

/**
 * A glance as it stands at `now`, for a page kept from earlier, loaded at `loadedAt` (MEDI-651). On a
 * later day its days move up. Once its avalanche forecast is over, it is the same answer the API gives
 * for an expired one, with no rating. A null time is a page from the network, which the API has checked.
 */
export function glanceAt(
  result: GlanceResult,
  now: number | null,
  loadedAt: number | null,
): GlanceResult {
  if (now === null || loadedAt === null || !result.ok) return result;
  // The weather has no zone when it didn't load, and the ratings still show then.
  const zone = result.glance.avalanche.timeZone || result.glance.weather.timeZone;
  const days = daysSince(loadedAt, now, zone);
  const glance = days === 0 ? result.glance : daysLater(result.glance, days);
  const { avalanche } = glance;
  if (!DATED.has(avalanche.status) || !isOver(avalanche.expiresAt, now)) {
    return days === 0 ? result : { ok: true, glance };
  }
  return {
    ok: true,
    glance: {
      ...glance,
      avalanche: {
        ...avalanche,
        status: "expired",
        level: null,
        day: "",
        dayName: "",
        today: null,
        tomorrow: null,
        problems: [],
        // The API sends no end of its own for a warning, so it goes with its forecast.
        warning: false,
        bulletin: null,
      },
      rowDanger: null,
      // Good snow needs danger known to be below High.
      goodSnow: null,
    },
  };
}

/** Whether any area's snow and wind stopped at Open-Meteo's daily limit: the page says so once. */
export function reachedDailyLimit(results: readonly GlanceResult[]): boolean {
  return results.some((r) => r.ok && r.glance.weather.status === "daily_limit");
}

/** The page's one sentence at the daily limit (design.md, Tone: what happened and what to do next). */
export const DAILY_LIMIT_MESSAGE =
  "Today's snow and wind can't be shown: Medi has used its weather data for the day. They come back after midnight UTC. Avalanche danger still shows.";
