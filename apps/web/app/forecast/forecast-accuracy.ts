// Domain for the forecast page's accuracy table (MEDI-346): how each weather model's water forecast
// has compared with the water measured at the nearest SNOTEL station over the last 60 days, or, in
// British Columbia, at the nearest provincial snow station (MEDI-373). Alberta has no feed Medi can
// read (docs/spikes/MEDI-372.md), so an Alberta point is told it isn't covered. The
// API's GET /weather/accuracy answer (docs/features/forecast-accuracy.md), when to ask for it and
// what the section shows. Pure functions only: no React, no fetch, no clock.

import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import { length, UNIT_SYSTEM, type UnitSystem } from "../../lib/units";
import type { ForecastState } from "./forecast";
import { asksSnowDepth, stationName, whereText, type ApiSnowStation } from "./measured-depth";
import type { RateLimited } from "../../lib/rate-limit";

/** How far back the scores reach, in days. */
export const ACCURACY_PERIOD_DAYS = 60;
/** A model needs at least this many scored days in the period to get a row. */
export const MIN_SCORED_DAYS = 14;

export interface ApiModelScore {
  /** The API's model id, such as "NcepNbmConus". */
  model: string;
  /** "NBM". */
  name: string;
  /** Days in the period with both a forecast and a station reading. */
  days: number;
  /** Mean of forecast minus measured water, inches a day: above 0 forecasts too much. */
  meanError: number;
  /** Mean size of the gap, inches a day. Never below 0. */
  meanAbsoluteError: number;
}

/** The networks a scored station can belong to, as the API names them. */
export type StationNetwork = "SNOTEL" | "BC snow station";

/** The licence statement British Columbia's data must carry wherever it is shown. */
export const BC_ATTRIBUTION =
  "Contains information licensed under the Open Government Licence - British Columbia.";

export interface ApiAccuracyStation extends ApiSnowStation {
  /** SNOTEL, or a British Columbia station; an answer that names none is SNOTEL. */
  network: StationNetwork;
}

export interface ApiForecastAccuracy {
  station: ApiAccuracyStation;
  /** The period's first and last day, "2026-10-30" and "2026-12-28". */
  from: string;
  to: string;
  models: ApiModelScore[];
}

// "no_station": no snow station within 25 miles. "not_enough_data": the API says the station has
// too few scored days. "not_covered": an Alberta point, which no source covers; no call is made.
// "unavailable": anything else, a missing route included.
export type AccuracyFailure = "no_station" | "not_enough_data" | "not_covered" | "unavailable";

/**
 * Whether the section is switched on: MEDI_ACCURACY_ENABLED is "true". It is off until the API
 * serves GET /weather/accuracy, so the page neither calls a route that isn't there nor shows a
 * section that can't load. Switch it on in the same change that ships the route.
 */
export function accuracyEnabled(env: Record<string, string | undefined>): boolean {
  return env.MEDI_ACCURACY_ENABLED === "true";
}

export type AccuracyResult =
  | { ok: true; accuracy: ApiForecastAccuracy }
  | { ok: false; failure: AccuracyFailure }
  | RateLimited;

/** Port: where the scores come from. lib/medi-api-client.ts is the adapter. */
export interface ForecastAccuracySource {
  getForecastAccuracy(coordinates: Coordinates): Promise<AccuracyResult>;
}

/** Whether the point is in Canada and in the named province, as the forecast's place names it. */
function inProvince(state: ForecastState, province: string): boolean {
  if (state.status !== "ready") return false;
  const { point } = state.forecast;
  return (
    point.countryCode.toUpperCase() === "CA" &&
    point.state.trim().toLowerCase() === province.toLowerCase()
  );
}

/**
 * Whether the point is in Alberta. The Alberta spike (MEDI-372) found no feed Medi can read, so
 * the section says Alberta is not covered.
 */
export function inAlberta(state: ForecastState): boolean {
  return inProvince(state, "Alberta");
}

/**
 * The points with a section: the US (SNOTEL), British Columbia (the province's stations), and
 * Alberta (to say it isn't covered).
 */
export function asksAccuracy(state: ForecastState): boolean {
  return asksSnowDepth(state) || inProvince(state, "British Columbia") || inAlberta(state);
}

/**
 * The scores for the typed point, or null when the page has no section for it: the section is
 * switched off, or the point is outside the US and British Columbia. An Alberta point is
 * "not_covered", with no call.
 */
export async function lookUpAccuracy(
  state: ForecastState,
  source: ForecastAccuracySource,
  enabled: boolean,
): Promise<AccuracyResult | null> {
  if (!enabled || !asksAccuracy(state)) return null;
  if (inAlberta(state)) return { ok: false, failure: "not_covered" };
  const parsed = parseCoordinates(state.input);
  if (!parsed.ok) return null;
  return source.getForecastAccuracy(parsed.coordinates);
}

// --- What the section shows ---

export interface AccuracyRow {
  /** The API's model id, unique in the table. */
  id: string;
  /** "NBM". */
  name: string;
  /** "0.11″". */
  miss: string;
  /** "Too much by 0.02″", "Too little by 0.03″" or "About right". */
  lean: string;
  /** "52". */
  days: string;
}

export type AccuracyView =
  | {
      kind: "table";
      /** "Red Mountain Pass SNOTEL" or "Mount Abbott, a BC snow station". */
      station: string;
      /** "0.5 miles away at 11,060 ft, 62 ft below this point". */
      where: string;
      url: string;
      /** "Oct 30 to Dec 28". */
      period: string;
      /** Smallest typical miss first. */
      rows: AccuracyRow[];
      /** The licence statement the station's data must carry, or null when it asks for none. */
      attribution: string | null;
    }
  | { kind: "not_enough_data"; station: string };

/** "0.11″": daily water is small, so two decimals. In metric, "3 mm" or "0.5 mm". */
export function waterText(inches: number, system: UnitSystem = UNIT_SYSTEM): string {
  return length(inches, { system, kind: "water", rounding: "hundredths" });
}

/** Whether the model tends to forecast too much or too little water. */
export function leanText(meanError: number, system: UnitSystem = UNIT_SYSTEM): string {
  const size = Math.round(Math.abs(meanError) * 100) / 100;
  if (size === 0) return "About right";
  return `${meanError > 0 ? "Too much" : "Too little"} by ${waterText(size, system)}`;
}

/** "Oct 30", read as a UTC day so the server's own zone can't move it. */
function shortDate(date: string): string {
  const day = new Date(`${date}T00:00:00Z`);
  if (Number.isNaN(day.getTime())) return date;
  return new Intl.DateTimeFormat("en-US", {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  }).format(day);
}

/** "Oct 30 to Dec 28". */
export function periodText(from: string, to: string): string {
  return `${shortDate(from)} to ${shortDate(to)}`;
}

/** The station's name with its network: "Red Mountain Pass SNOTEL", "Mount Abbott, a BC snow station". */
export function accuracyStationName(station: ApiAccuracyStation): string {
  return station.network === "BC snow station"
    ? `${station.name}, a BC snow station`
    : stationName(station.name);
}

/**
 * Everything the section writes: a row for each model with enough scored days, smallest typical
 * miss first, or "not enough data" when no model has enough.
 */
export function accuracyView(
  accuracy: ApiForecastAccuracy,
  pointElevationFeet: number,
  units: UnitSystem = UNIT_SYSTEM,
): AccuracyView {
  const station = accuracyStationName(accuracy.station);
  const scored = accuracy.models
    .filter((m) => m.days >= MIN_SCORED_DAYS)
    .sort((a, b) => a.meanAbsoluteError - b.meanAbsoluteError || a.name.localeCompare(b.name));
  if (scored.length === 0) return { kind: "not_enough_data", station };
  return {
    kind: "table",
    station,
    where: whereText(accuracy.station, pointElevationFeet, units),
    url: accuracy.station.url,
    period: periodText(accuracy.from, accuracy.to),
    attribution: accuracy.station.network === "BC snow station" ? BC_ATTRIBUTION : null,
    rows: scored.map((m) => ({
      id: m.model,
      name: m.name,
      miss: waterText(m.meanAbsoluteError, units),
      lean: leanText(m.meanError, units),
      days: String(m.days),
    })),
  };
}
