// Domain for the probability view of the snow field (MEDI-91): turns the API's
// GET /weather/probabilities answer into bands the charts draw and words the readings show. Pure
// functions only: no React, no fetch, no clock.

import { parseCoordinates, type Coordinates, type LookupInput } from "../../lib/coordinates";
import { dayName, inches, type ForecastFailure } from "./forecast";

// --- The API's answer (GET /weather/probabilities), only the fields the page uses ---

/** The 10th, 25th, 50th, 75th and 90th percentile across members, and how many members. */
export interface ApiSpread {
  p10: number;
  p25: number;
  p50: number;
  p75: number;
  p90: number;
  members: number;
}

export interface ApiChance {
  atLeast: number;
  /** Percent, or null when no member fully covers the day. */
  chance: number | null;
  members: number;
}

/** How an ensemble is made: physics, or machine-learned. */
export type EnsembleKind = "conventional" | "ai";

export interface ApiProbabilityModel {
  id: string;
  name: string;
  /** Set on each model; combined mixes both kinds and has none. */
  kind?: EnsembleKind;
  members: number;
  hourly: {
    snowTotal: (ApiSpread | null)[];
    precipitationTotal: (ApiSpread | null)[];
    /** Only from the ensembles that send gusts (GFS and ECMWF). */
    gust: (ApiSpread | null)[];
  };
  daily: { date: string; snow: ApiChance[] }[];
}

export interface ApiProbabilities {
  /** Local times with their offset, such as "2026-02-19T00:00:00-07:00". */
  times: string[];
  dates: string[];
  models: ApiProbabilityModel[];
  /** Every model's members together, each model weighted equally. */
  combined: ApiProbabilityModel;
}

export type ProbabilityResult =
  | { ok: true; probabilities: ApiProbabilities }
  | { ok: false; failure: ForecastFailure | "signed_out" };

/** Port: where the probabilities for a point come from. lib/medi-api-client.ts is the adapter. */
export interface WeatherProbabilitySource {
  getWeatherProbabilities(coordinates: Coordinates): Promise<ProbabilityResult>;
}

/** The probabilities for the typed point, or null when the point is missing or doesn't parse. */
export async function lookUpProbabilities(
  input: LookupInput,
  source: WeatherProbabilitySource,
): Promise<ProbabilityResult | null> {
  const parsed = parseCoordinates(input);
  return parsed.ok ? source.getWeatherProbabilities(parsed.coordinates) : null;
}

// --- The band style, in one place (design.md: Ensemble percentiles) ---

/**
 * Which percentiles make each band. The colours are the --band-outer, --band-inner and
 * --band-middle tokens in globals.css. Change both here to restyle the bands.
 */
export const BANDS = {
  outer: { low: "p10", high: "p90", words: "10th to 90th percentile" },
  inner: { low: "p25", high: "p75", words: "25th to 75th percentile" },
  middle: { at: "p50", words: "Median" },
} as const;

/** The snow amounts the chances table lists, in inches, as the API sends them. */
export const SNOW_THRESHOLDS = [1, 6, 12] as const;

/** The ensembles' grid, for the note that they can miss local mountain effects. */
export const ENSEMBLE_GRID_KM = 25;

// --- What the page draws ---

export interface Band {
  outerLow: number;
  innerLow: number;
  middle: number;
  innerHigh: number;
  outerHigh: number;
  members: number;
}

export interface ChanceDay {
  date: string;
  dayName: string;
  /** One per threshold in SNOW_THRESHOLDS: the chance in percent, or null when not known. */
  chances: (number | null)[];
  /** The most members behind any of the day's chances; 0 when the day isn't covered. */
  members: number;
}

export interface ProbabilityView {
  /** One per hour of the snow field, lined up by local time; null when no member has a value. */
  snowTotal: (Band | null)[];
  precipitationTotal: (Band | null)[];
  gust: (Band | null)[];
  days: ChanceDay[];
  /** The ensembles behind the combined numbers, such as "GFS ensemble". */
  modelNames: string[];
  members: number;
}

function toBand(spread: ApiSpread | null | undefined): Band | null {
  if (!spread || spread.members <= 0) return null;
  return {
    outerLow: spread[BANDS.outer.low],
    innerLow: spread[BANDS.inner.low],
    middle: spread[BANDS.middle.at],
    innerHigh: spread[BANDS.inner.high],
    outerHigh: spread[BANDS.outer.high],
    members: spread.members,
  };
}

/** "2026-02-19T00:00:00-07:00" and "2026-02-19T00:00-07:00" give the same key. */
function hourKey(time: string): string {
  return time.slice(0, 16) + time.slice(16).replace(/^:\d{2}(\.\d+)?/, "");
}

/**
 * The combined ensemble lined up with the snow field's hours. Totals run from each answer's first
 * hour, so the two must start at the same hour, or the bands would sit on a different baseline
 * from the models: then this returns null, and the page says the probabilities didn't load.
 */
export function toProbabilityView(api: ApiProbabilities, times: string[]): ProbabilityView | null {
  if (times.length === 0 || api.times.length === 0) return null;
  if (hourKey(api.times[0]!) !== hourKey(times[0]!)) return null;
  const index = new Map<string, number>();
  api.times.forEach((t, i) => {
    if (!index.has(hourKey(t))) index.set(hourKey(t), i);
  });
  const { combined } = api;
  const line = (series: (ApiSpread | null)[]) =>
    times.map((t) => {
      const i = index.get(hourKey(t));
      return i === undefined ? null : toBand(series[i]);
    });
  const days = combined.daily.map((day): ChanceDay => {
    const picked = SNOW_THRESHOLDS.map((at) => day.snow.find((c) => c.atLeast === at));
    return {
      date: day.date,
      dayName: dayName(day.date),
      chances: picked.map((c) => (c && c.members > 0 ? c.chance : null)),
      members: Math.max(0, ...picked.map((c) => c?.members ?? 0)),
    };
  });
  return {
    snowTotal: line(combined.hourly.snowTotal),
    precipitationTotal: line(combined.hourly.precipitationTotal),
    gust: line(combined.hourly.gust),
    days,
    modelNames: api.models.map((m) => m.name),
    members: combined.members,
  };
}

/** A band at one hour in words: "3.1 to 7.0" likely, "1.0 to 9.2" possible, "5.0" the median. */
export interface BandWords {
  likely: string;
  possible: string;
  middle: string;
  members: number;
}

export function bandWords(band: Band | null, format: (v: number) => string): BandWords | null {
  if (!band) return null;
  const span = (low: number, high: number) =>
    format(low) === format(high) ? format(low) : `${format(low)} to ${format(high)}`;
  return {
    likely: span(band.innerLow, band.innerHigh),
    possible: span(band.outerLow, band.outerHigh),
    middle: format(band.middle),
    members: band.members,
  };
}

export const snowWords = (band: Band | null) => bandWords(band, inches);
export const waterWords = (band: Band | null) => bandWords(band, (v) => v.toFixed(2));
export const gustWords = (band: Band | null) => bandWords(band, (v) => String(Math.round(v)));

/**
 * "35%", or "<1%" for a chance that rounds to 0 but isn't 0 (short, so the table fits 360 px;
 * screen readers hear "under 1%"), or null for a dash.
 */
export function chanceText(chance: number | null): string | null {
  if (chance === null) return null;
  if (chance > 0 && chance < 0.5) return "<1%";
  return `${Math.round(chance)}%`;
}

/** Why the probability view isn't there, in one plain sentence with what to do next. */
export function probabilityFailureText(
  failure: ForecastFailure | "out_of_step" | "signed_out",
): string {
  switch (failure) {
    case "daily_limit":
      return "Medi has used all of today's weather data calls, so the probabilities didn't load. Try again tomorrow. The models view still works.";
    case "signed_out":
      return "Your sign-in ended before the probabilities loaded. Reload the page to sign in again. The models view still works.";
    case "out_of_step":
      return "The probabilities didn't line up with this forecast's hours, so Medi isn't showing them. Try again in a few minutes. The models view still works.";
    case "not_covered":
    case "unavailable":
      return "Medi couldn't load the probabilities. Try again in a few minutes. The models view still works.";
  }
}
