// Each saved area's line on the dashboard (MEDI-135): today's snow, wind and avalanche danger from the
// API's GET /areas/{id}/glance, turned into words. Pure functions only: no React, no fetch, no clock.
// The API adds up the models' hours and applies the forecast page's snow rules; this only words them.
// The glance also carries the comparison table's numbers (MEDI-293); the row uses only today's.

import { length, lengthRange } from "../../lib/units";

/** The lowest and highest model's snow over a window, in inches, and how many models cover all of it. */
export interface ApiSnowRange {
  low: number;
  high: number;
  models: number;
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

/** The weather part of the API's answer. Only "ok" has values. */
export interface ApiGlanceWeather {
  status: "ok" | "daily_limit" | "not_covered" | "failed";
  /** Today's snowfall in inches across the models with the whole day; null when none has it. */
  snow: { low: number; middle: number; high: number } | null;
  noSnow: boolean;
  modelsDisagree: boolean;
  gustMph: number | null;
  /** Snow from the current hour; null when no model covers the whole window. */
  next24h: ApiSnowRange | null;
  next3d: ApiSnowRange | null;
  next7d: ApiSnowRange | null;
  /** The middle of the models' highest gusts in the next 24 hours, with where it comes from in degrees. */
  peakGust: { mph: number; directionDeg: number | null } | null;
  /** Today's high and low, the middle of the models, in °F. */
  highF: number | null;
  lowF: number | null;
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
  /** Whether a special public avalanche warning is in effect; the forecast page has its text. */
  warning: boolean;
  /** The center's short name, such as "CAIC"; "" when no forecast came back. */
  centerShortName: string;
  /** Each day's danger by band; null when the forecast has no such day or no ratings. */
  today: ApiBandDangers | null;
  tomorrow: ApiBandDangers | null;
  /** Today's avalanche problem names, primary first. */
  problems: string[];
}

export interface ApiGlance {
  /** The area's elevation in feet; null when its point couldn't be looked up. */
  elevationFeet: number | null;
  weather: ApiGlanceWeather;
  avalanche: ApiGlanceAvalanche;
  /** The nearest SNOTEL station with a recent reading; null when there is none. */
  station: ApiGlanceStation | null;
}

/** The glance, or nothing when the API couldn't be read for this area. */
export type GlanceResult = { ok: true; glance: ApiGlance } | { ok: false };

/** Port: the API's GET /areas/{id}/glance, for the session's user. lib/medi-api-client.ts is the adapter. */
export interface GlanceSource {
  getAreaGlance(id: string): Promise<GlanceResult>;
}

/** One decimal, as the forecast page writes snow: "1.4″". */
const TENTHS = { rounding: "tenths" } as const;

/**
 * Today's snow and wind in one line, or null when there is nothing to say in the row: at the daily
 * limit the page says so once, above the list. The forecast page's rules: "No snow" when the high
 * rounds to 0.0; the range when the models disagree; else the average.
 */
export function weatherText(weather: ApiGlanceWeather): string | null {
  switch (weather.status) {
    case "daily_limit":
      return null;
    case "not_covered":
      return "No weather forecast covers this area.";
    case "failed":
      return "Today's snow and wind didn't load.";
  }
  const { snow, gustMph } = weather;
  let snowText: string;
  if (snow === null) snowText = "Snow: no model has all of today";
  else if (weather.noSnow) snowText = "No snow today";
  else if (weather.modelsDisagree) {
    snowText = `Snow today ${lengthRange(snow.low, snow.high, TENTHS)}, models disagree`;
  } else snowText = `Snow today ${length(snow.middle, TENTHS)}`;
  return gustMph === null ? snowText : `${snowText}, gusts ${Math.round(gustMph)} mph`;
}

const DANGER_WORDS = ["Low", "Moderate", "Considerable", "High", "Extreme"];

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
      return sentence("The avalanche forecast has expired.");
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

/** The row's words for a warning in effect. Never in a danger colour: those are for ratings. */
export const WARNING_MESSAGE = "Avalanche warning in effect";

/** Whether any area's snow and wind stopped at Open-Meteo's daily limit: the page says so once. */
export function reachedDailyLimit(results: readonly GlanceResult[]): boolean {
  return results.some((r) => r.ok && r.glance.weather.status === "daily_limit");
}

/** The page's one sentence at the daily limit (design.md, Tone: what happened and what to do next). */
export const DAILY_LIMIT_MESSAGE =
  "Today's snow and wind can't be shown: Medi has used its weather data for the day. They come back after midnight UTC. Avalanche danger still shows.";

/** What a row says when its glance didn't load at all. */
export const GLANCE_FAILED_MESSAGE =
  "Today's conditions didn't load. Reload the page in a few minutes.";
