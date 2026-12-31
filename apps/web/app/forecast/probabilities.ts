// Domain for the chance bands on the snow field (MEDI-91, MEDI-300): turns the API's
// GET /weather/probabilities answer into one view per ensemble, the bands the charts draw, the
// chance rows and the words the readings show. Pure functions only: no React, no fetch, no clock.

import { parseCoordinates, type Coordinates, type LookupInput } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import { length, lengthRange } from "../../lib/units";
import { dayName, listWords, type ForecastFailure } from "./forecast";
import { factorText } from "./terrain-adjustment";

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

/**
 * One day's snowfall across members, from each member's day total: the 10th, 50th and 90th
 * percentile, in inches, and how many members fully cover the day.
 */
export interface ApiDaySnowfall {
  p10: number;
  p50: number;
  p90: number;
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
  /**
   * What this ensemble's water is multiplied by for the adjusted chances (MEDI-339). Left out when it
   * has no factor, and on combined, which mixes them.
   */
  adjustmentFactor?: number;
  hourly: {
    /** From members anchored to their parent model. The API's raw members are not read here. */
    snowTotal: (ApiSpread | null)[];
    precipitationTotal: (ApiSpread | null)[];
    /** Only from the ensembles that send gusts (GFS and ECMWF). */
    gust: (ApiSpread | null)[];
    /**
     * snowTotal with each run's water adjusted first (MEDI-633); left out when no ensemble behind it
     * has a factor. The API also sends adjustedPrecipitationTotal, which the page draws nowhere.
     */
    adjustedSnowTotal?: (ApiSpread | null)[];
    /**
     * The members' temperature in °F at the shown elevation (MEDI-854), null where the ensemble sends
     * none. Left out when the API sent no list, or a bad one.
     */
    temperature?: (ApiSpread | null)[];
  };
  /** `snowfall` is null when no member fully covers the day, or an older API sent none. */
  daily: {
    date: string;
    snow: ApiChance[];
    snowfall: ApiDaySnowfall | null;
    /** The chances with the water adjusted first (MEDI-339); left out when the API sent none. */
    adjustedSnow?: ApiChance[];
  }[];
}

export interface ApiProbabilities {
  /** Local times with their offset, such as "2026-02-19T00:00:00-07:00". */
  times: string[];
  dates: string[];
  models: ApiProbabilityModel[];
  /** Every model's members together, each model weighted equally. */
  combined: ApiProbabilityModel;
  /** The snow station behind the ensembles' factors (MEDI-339); left out when none is adjusted. */
  adjustment?: { stationName: string };
  /** When the data came from Open-Meteo, ISO 8601; left out when the API didn't say. */
  fetchedAt?: string;
}

export type ProbabilityResult =
  | { ok: true; probabilities: ApiProbabilities }
  | { ok: false; failure: ForecastFailure | "signed_out" }
  | RateLimited;

/**
 * Port: where the probabilities for a point come from. lib/medi-api-client.ts is the adapter. With
 * `elevationFeet` they are for that elevation of the place (MEDI-350).
 */
export interface WeatherProbabilitySource {
  getWeatherProbabilities(
    coordinates: Coordinates,
    elevationFeet?: number | null,
  ): Promise<ProbabilityResult>;
}

/** The probabilities for the typed point, or null when the point is missing or doesn't parse. */
export async function lookUpProbabilities(
  input: LookupInput,
  source: WeatherProbabilitySource,
  elevationFeet: number | null = null,
): Promise<ProbabilityResult | null> {
  const parsed = parseCoordinates(input);
  if (!parsed.ok) return null;
  return elevationFeet === null
    ? source.getWeatherProbabilities(parsed.coordinates)
    : source.getWeatherProbabilities(parsed.coordinates, elevationFeet);
}

// --- The band style, in one place (design.md: Ensemble percentiles) ---

/**
 * Which percentiles make each band, and the key's words for it. The colours are the
 * --band-outer, --band-inner and --band-middle tokens in globals.css. Change both here to restyle
 * the bands.
 */
export const BANDS = {
  outer: { low: "p10", high: "p90", words: "8 in 10 runs fall in the wide band." },
  inner: { low: "p25", high: "p75", words: "Half fall in the bright band." },
  middle: { at: "p50" },
} as const;

/** The snow amounts the chance rows list, in inches, as the API sends them. */
export const SNOW_THRESHOLDS = [1, 6, 12] as const;

/** The ensembles' grid, for the note that they can miss local mountain effects. */
export const ENSEMBLE_GRID_KM = 25;

/** What the snow bands and chances are (MEDI-853): the limits are the API's, in ensemble.go. */
export const ANCHOR_NOTE =
  "So the snow bands and chances use members (an ensemble's runs) anchored to their parent model, the single model the ensemble comes from. Each day, Medi multiplies the water in all of an ensemble's runs by one number, from 0.5 to 2.5, to bring their average to the parent's. The parent sets the amount and the runs show the spread. On a day with almost no water, or past the end of the parent's run, the runs count as they are.";

/** The id of the choice that mixes every ensemble's runs. */
export const COMBINED_ID = "combined";

// --- What the page draws ---

export interface Band {
  outerLow: number;
  innerLow: number;
  middle: number;
  innerHigh: number;
  outerHigh: number;
  members: number;
}

/**
 * The chance rows and the snow total's bands with each run's water adjusted first, and how that was
 * done (MEDI-339, MEDI-633). Both come from the same runs, so they agree; the page shows both or
 * neither.
 */
export interface AdjustedChances {
  days: Pick<ChanceDay, "date" | "chances">[];
  /** One band per hour of the snow field, like the ensemble's raw snowTotal. */
  snowTotal: (Band | null)[];
  note: string;
}

export interface ChanceDay {
  date: string;
  dayName: string;
  /** One per threshold in SNOW_THRESHOLDS: the chance in percent, or null when not known. */
  chances: (number | null)[];
  /** The most members behind any of the day's chances; 0 when the day isn't covered. */
  members: number;
}

/** One choice in the ensemble select: all of them together, or one ensemble. */
export interface EnsembleView {
  /** COMBINED_ID, or the API's model id, such as "GfsEnsemble". */
  id: string;
  /** The API's name, such as "GFS ensemble"; "All models" for all together. */
  name: string;
  /** The select's words: "All five ensembles together", or "GFS ensemble, 31 runs". */
  label: string;
  /** The line under the key: "From all five ensembles together, 82 runs." */
  source: string;
  members: number;
  /** One per hour of the snow field, lined up by local time; null when no member has a value. */
  snowTotal: (Band | null)[];
  gust: (Band | null)[];
  /** Whether any shown hour has a gust band. AI ensembles send no gusts. */
  hasGust: boolean;
  temperature: (Band | null)[];
  /** Whether any shown hour has a temperature band. */
  hasTemperature: boolean;
  days: ChanceDay[];
  /** Null when no factor changes these chances: the page then shows the raw numbers alone. */
  adjusted: AdjustedChances | null;
  /** Why this one ensemble has no adjusted rows while another has; empty otherwise. */
  unadjustedNote: string;
}

export interface ProbabilityView {
  /** All together first, then each ensemble in the API's order. */
  ensembles: EnsembleView[];
  /** The names of the ensembles that send gusts, such as "GFS ensemble". */
  gustNames: string[];
  /** The names of the ensembles that send temperature. */
  temperatureNames: string[];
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

const COUNT_WORDS = ["", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"];

/** "All five ensembles together", from the number of ensembles the API sent, never a fixed count. */
export function combinedLabel(count: number): string {
  if (count === 2) return "Both ensembles together";
  if (count < 2) return "All ensembles together";
  return `All ${COUNT_WORDS[count] ?? String(count)} ensembles together`;
}

/** The chance at each threshold, in order; null where no member covers the day. */
function chancesOf(snow: ApiChance[]): (number | null)[] {
  return SNOW_THRESHOLDS.map((at) => {
    const c = snow.find((x) => x.atLeast === at);
    return c && c.members > 0 ? c.chance : null;
  });
}

/** The explanation under the adjusted rows: the factor, the station, and who has no factor. */
function adjustmentNote(
  factored: ApiProbabilityModel[],
  unfactored: ApiProbabilityModel[],
  stationName: string,
): string {
  const factors = factored.map((m) => m.adjustmentFactor!);
  const low = factorText(Math.min(...factors));
  const high = factorText(Math.max(...factors));
  const range = low === high ? `× ${low}` : `× ${low} to ${high} by ensemble`;
  const sentences = [
    `Adjusted for terrain: before snow is worked out, each run's water is multiplied by its model's factor (${range}), from ${stationName}.`,
    "A factor compares the water that snow station measured with what the model forecast.",
  ];
  if (unfactored.length > 0) {
    const names = listWords(unfactored.map((m) => `the ${m.name}`));
    const whose = unfactored.length === 1 ? "its" : "their";
    sentences.push(`No factor for ${names}, so ${whose} runs are not adjusted.`);
  }
  return sentences.join(" ");
}

/**
 * One choice's adjusted chances: all together when any ensemble has a factor, one ensemble when it
 * has its own. Null without a station, a factor, an adjusted chance on every day, or adjusted bands.
 * `line` lines a series up with the snow field's hours.
 */
function adjustedChances(
  api: ApiProbabilities,
  model: ApiProbabilityModel,
  line: (series: (ApiSpread | null)[]) => (Band | null)[],
): AdjustedChances | null {
  const stationName = api.adjustment?.stationName;
  const behind = model === api.combined ? api.models : [model];
  const factored = behind.filter((m) => m.adjustmentFactor !== undefined);
  if (!stationName || factored.length === 0) return null;
  const { adjustedSnowTotal } = model.hourly;
  if (!adjustedSnowTotal || !model.daily.every((d) => d.adjustedSnow)) return null;
  return {
    days: model.daily.map((d) => ({ date: d.date, chances: chancesOf(d.adjustedSnow!) })),
    snowTotal: line(adjustedSnowTotal),
    note: adjustmentNote(
      factored,
      behind.filter((m) => m.adjustmentFactor === undefined),
      stationName,
    ),
  };
}

const runs = (members: number) => `${members} ${members === 1 ? "run" : "runs"}`;

/**
 * Every ensemble lined up with the snow field's hours. Totals run from each answer's first hour,
 * so the two must start at the same hour, or the bands would sit on a different baseline from the
 * models: then this returns null, and the page says the chances didn't load.
 */
export function toProbabilityView(api: ApiProbabilities, times: string[]): ProbabilityView | null {
  if (times.length === 0 || api.times.length === 0) return null;
  if (hourKey(api.times[0]!) !== hourKey(times[0]!)) return null;
  const index = new Map<string, number>();
  api.times.forEach((t, i) => {
    if (!index.has(hourKey(t))) index.set(hourKey(t), i);
  });
  const line = (series: (ApiSpread | null)[]) =>
    times.map((t) => {
      const i = index.get(hourKey(t));
      return i === undefined ? null : toBand(series[i]);
    });
  const ensemble = (
    model: ApiProbabilityModel,
    id: string,
    label: string,
    source: string,
  ): EnsembleView => {
    const gust = line(model.hourly.gust);
    const temperature = line(model.hourly.temperature ?? []);
    return {
      id,
      name: model.name,
      label,
      source,
      members: model.members,
      snowTotal: line(model.hourly.snowTotal),
      gust,
      hasGust: gust.some((b) => b !== null),
      temperature,
      hasTemperature: temperature.some((b) => b !== null),
      days: model.daily.map((day): ChanceDay => {
        const picked = SNOW_THRESHOLDS.map((at) => day.snow.find((c) => c.atLeast === at));
        return {
          date: day.date,
          dayName: dayName(day.date),
          chances: chancesOf(day.snow),
          members: Math.max(0, ...picked.map((c) => c?.members ?? 0)),
        };
      }),
      adjusted: adjustedChances(api, model, line),
      unadjustedNote:
        model !== api.combined &&
        api.adjustment &&
        model.adjustmentFactor === undefined &&
        api.models.some((m) => m.adjustmentFactor !== undefined)
          ? `No terrain adjustment is available for the ${model.name}.`
          : "",
    };
  };
  const together = combinedLabel(api.models.length);
  const ensembles = [
    ensemble(
      api.combined,
      COMBINED_ID,
      together,
      `From ${together.toLowerCase()}, ${runs(api.combined.members)}.`,
    ),
    ...api.models.map((m) =>
      ensemble(m, m.id, `${m.name}, ${runs(m.members)}`, `From the ${m.name}, ${runs(m.members)}.`),
    ),
  ];
  const namesWith = (has: (e: EnsembleView) => boolean) =>
    ensembles
      .slice(1)
      .filter(has)
      .map((e) => e.name);
  return {
    ensembles,
    gustNames: namesWith((e) => e.hasGust),
    temperatureNames: namesWith((e) => e.hasTemperature),
  };
}

/** The chosen ensemble, or all of them together when the choice is unset or no longer sent. */
export function pickEnsemble(view: ProbabilityView, id: string | null): EnsembleView {
  return view.ensembles.find((e) => e.id === id) ?? view.ensembles[0]!;
}

/**
 * The quiet line on the gust row: why it has no bands, or which ensembles its bands come from
 * when only some send gusts. Empty when every ensemble behind the bands sends gusts.
 */
export function gustNote(view: ProbabilityView, ensemble: EnsembleView): string {
  return sentNote(view, ensemble, "gusts", "Gust", ensemble.hasGust, view.gustNames);
}

/** The same line on the temperature row (MEDI-854). */
export function temperatureNote(view: ProbabilityView, ensemble: EnsembleView): string {
  const { hasTemperature } = ensemble;
  const names = view.temperatureNames;
  return sentNote(view, ensemble, "temperature", "Temperature", hasTemperature, names);
}

function sentNote(
  view: ProbabilityView,
  ensemble: EnsembleView,
  what: string,
  bands: string,
  has: boolean,
  names: string[],
): string {
  if (!has) {
    return ensemble.id === COMBINED_ID
      ? `No ensemble sends ${what} here, so this row has no bands.`
      : `The ${ensemble.name} sends no ${what}, so this row has no bands.`;
  }
  if (ensemble.id !== COMBINED_ID) return "";
  if (names.length >= view.ensembles.length - 1) return "";
  return `${bands} bands come from the ${listWords(names)} only.`;
}

/** One row of the chance rows: a threshold and a cell for each day the charts show. */
export interface ChanceRow {
  atLeast: number;
  label: string;
  cells: { date: string; chance: number | null }[];
}

/**
 * The chance of at least 1, 6 and 12 inches for each date the charts show, in the charts' order.
 * A date the ensemble has no day for, or doesn't cover, has a null chance: a dash.
 */
export function chanceRows(
  days: Pick<ChanceDay, "date" | "chances">[],
  dates: string[],
): ChanceRow[] {
  const byDate = new Map(days.map((d) => [d.date, d]));
  return SNOW_THRESHOLDS.map((atLeast, k) => ({
    atLeast,
    label: `${length(atLeast)} or more`,
    cells: dates.map((date) => ({ date, chance: byDate.get(date)?.chances[k] ?? null })),
  }));
}

/**
 * A band at one hour in words: "3.1 to 7.0" likely, "1.0 to 9.2" possible, "5.0" the median. Snow
 * carries its unit: "3.1–7.0″".
 */
export interface BandWords {
  likely: string;
  possible: string;
  middle: string;
  members: number;
}

export function bandWords(
  band: Band | null,
  format: (v: number) => string,
  span: (low: number, high: number) => string = (low, high) =>
    format(low) === format(high) ? format(low) : `${format(low)} to ${format(high)}`,
): BandWords | null {
  if (!band) return null;
  return {
    likely: span(band.innerLow, band.innerHigh),
    possible: span(band.outerLow, band.outerHigh),
    middle: format(band.middle),
    members: band.members,
  };
}

const SNOW_TENTHS = { rounding: "tenths" } as const;
export const snowWords = (band: Band | null) =>
  bandWords(
    band,
    (v) => length(v, SNOW_TENTHS),
    (low, high) => lengthRange(low, high, SNOW_TENTHS),
  );
/** Gusts in whole mph and temperatures in whole °F: "18 to 27", "-5 to 3". */
const wholeWords = (band: Band | null) => bandWords(band, (v) => String(Math.round(v)));
export const gustWords = wholeWords;
export const temperatureWords = wholeWords;

/**
 * "35%", or "<1%" for a chance that rounds to 0 but isn't 0 (short, so a day's cell fits 360 px;
 * screen readers hear "under 1%"), or null for a dash.
 */
export function chanceText(chance: number | null): string | null {
  if (chance === null) return null;
  if (chance > 0 && chance < 0.5) return "<1%";
  return `${Math.round(chance)}%`;
}

/** Why the chance bands aren't there, in one plain sentence with what to do next. */
export function probabilityFailureText(
  failure: ForecastFailure | "out_of_step" | "signed_out",
): string {
  switch (failure) {
    case "daily_limit":
      return "Medi has used all of today's weather data calls, so the chance bands didn't load. Try again tomorrow. The model lines still show.";
    case "signed_out":
      return "Your sign-in ended before the chance bands loaded. Reload the page to sign in again. The model lines still show.";
    case "out_of_step":
      return "The chance bands didn't line up with this forecast's hours, so Medi isn't showing them. Try again in a few minutes. The model lines still show.";
    case "not_covered":
    case "unavailable":
      return "Medi couldn't load the chance bands. Try again in a few minutes. The model lines still show.";
  }
}
