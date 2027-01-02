// The "By elevation" table's numbers and words (MEDI-653, docs/features/forecast-elevations.md). Pure
// functions only: no React, no fetch, no clock. Each elevation's numbers come from its own forecast
// answer, so one that didn't load is dashes.
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
import { length, speed, temperature, UNIT_SYSTEM, type UnitSystem } from "../../lib/units";
import { feetText, type ElevationOption } from "../areas/elevations";
import { localDate, toDayCards } from "./day-strip";
import {
  dayName,
  mean,
  median,
  toModelSeries,
  waterOver,
  type ApiForecast,
  type ModelSeries,
  type Value,
} from "./forecast";
import { currentHour } from "./right-now";
import { snowType } from "./snow-math";
import { clockWords } from "./stake";
import { knownZone } from "./time-text";

/** The wait the API gave when the user's request limit held a forecast back (MEDI-487). */
type Limited = Pick<RateLimited, "retryAfterSeconds">;

/** An elevation the area follows with its forecast, or null when that didn't load. */
export interface ElevationForecast {
  option: ElevationOption;
  forecast: ApiForecast | null;
  /** Set only when the request limit is why there is no forecast. */
  limited?: Limited;
}

/** The snow windows, in hours from the current one: the same as the Areas table's (weather/today.go). */
const SNOW_HOURS = { next24h: 24, next3d: 3 * 24, next7d: 7 * 24 } as const;
const WEEK_HOURS = SNOW_HOURS.next7d;
const HOUR_MS = 3_600_000;

/** How far below an elevation the freezing level still reads as near it: about 3.5°F. */
export const NEAR_FREEZING_FEET = 1_000;

/** Daytime, as on the day cards. */
const DAY_FROM = 6;
const DAY_TO = 18;

/** One elevation's cells in words; null for each value there is none of. */
export interface ElevationCells {
  feet: number;
  /** False when this elevation's forecast didn't load. */
  loaded: boolean;
  /** Set only when the request limit is why it didn't. */
  limited?: Limited;
  next24h: string | null;
  next3d: string | null;
  next7d: string | null;
  /** "Light, 17 to 1", over the 7 days. */
  type: string | null;
  /** "9° / 21°", today's low and high. */
  temperatures: string | null;
  /** "Below freezing all week". */
  freezing: string | null;
}

export interface ByElevationView {
  rows: ElevationCells[];
  /** Today's wind, once: the models give one wind for the place, whatever the elevation. */
  wind: { speed: string | null; gusts: string | null } | null;
}

/**
 * The hours that start in the `hours` from the current one, or none when the forecast doesn't reach
 * that far. One hour short is allowed, for the night the clocks change, as in the API's windowHours.
 */
export function windowFrom(times: string[], from: number, hours: number): number[] {
  const start = Date.parse(times[from] ?? "");
  const found = times.flatMap((time, i) => {
    const at = Date.parse(time);
    return at >= start && at < start + hours * HOUR_MS ? [i] : [];
  });
  return found.length >= hours - 1 ? found : [];
}

/** A model's snow over the hours, or null when any of them has none: a gap is never 0. */
function snowOver(model: ModelSeries, hours: number[]): Value {
  let total = 0;
  for (const i of hours) {
    const snow = model.hours[i]?.snowfall ?? null;
    if (snow === null) return null;
    total += snow;
  }
  return hours.length > 0 ? total : null;
}

/** The models' average snow over the hours, among those with every hour. */
function averageSnow(models: ModelSeries[], hours: number[], system: UnitSystem): string | null {
  const totals = models.flatMap((m) => snowOver(m, hours) ?? []);
  return totals.length > 0 ? length(mean(totals), { system }) : null;
}

/** "Light, 17 to 1", "Rain", "Too little snow", or null when no model covers the hours. */
function typeWords(models: ModelSeries[], hours: number[]): string | null {
  const falls = models.flatMap((m) => {
    const snow = snowOver(m, hours);
    if (snow === null) return [];
    const water = (kind: "snowWater" | "rainWater") => waterOver(m, hours, kind);
    return [{ snow, snowWater: water("snowWater"), rainWater: water("rainWater") }];
  });
  if (falls.length === 0) return null;
  const type = snowType(falls);
  if (!type) return "Too little snow";
  return type.ratio === undefined ? type.word : `${type.word}, ${type.ratio} to 1`;
}

/** "this afternoon", "Thu afternoon", "early Fri": the words the API's thaw note uses. */
function partOfDay(time: string, today: string): string {
  const hour = Number(time.slice(11, 13));
  const date = time.slice(0, 10);
  const day = date === today ? "this" : dayName(date).slice(0, 3);
  if (hour < DAY_FROM) return date === today ? "early today" : `early ${day}`;
  return `${day} ${hour < 12 ? "morning" : hour < DAY_TO ? "afternoon" : "evening"}`;
}

/**
 * The freezing level over the hours, held against the elevation: the first time it is above, else
 * when it comes nearest if that is within NEAR_FREEZING_FEET, else that it stays below. The level is
 * the middle of the models', as in the API's thaw note. Null when no model sends it, or when hours
 * are missing and those there are say nothing is near: then "all week" isn't known.
 */
export function freezingWords(
  models: ModelSeries[],
  times: string[],
  hours: number[],
  feet: number,
): string | null {
  const levels = hours.flatMap((i) => {
    const sent = models.flatMap((m) => m.hours[i]?.freezingLevel ?? []);
    return sent.length > 0 ? [{ i, level: median(sent) }] : [];
  });
  const [first] = levels;
  if (!first) return null;
  const whole = levels.length === hours.length;
  const today = times[hours[0]!]!.slice(0, 10);
  const above = levels.find((l) => l.level > feet);
  if (above) {
    return whole && levels.every((l) => l.level > feet)
      ? "Above freezing all week"
      : `Above freezing ${partOfDay(times[above.i]!, today)}`;
  }
  const nearest = levels.reduce((a, b) => (b.level > a.level ? b : a), first);
  if (feet - nearest.level <= NEAR_FREEZING_FEET) {
    return `Near freezing ${partOfDay(times[nearest.i]!, today)}`;
  }
  return whole ? "Below freezing all week" : null;
}

const consensusOf = (forecast: ApiForecast) => toModelSeries(forecast).filter((m) => m.inConsensus);

/** Today's day card, so the table and the 14 days agree. */
function todaysCard(forecast: ApiForecast, now: Date) {
  const today = localDate(now, knownZone(forecast.point.timeZone));
  return toDayCards(forecast).find((card) => card.date === today) ?? null;
}

function cellsOf(
  { option, forecast, limited }: ElevationForecast,
  now: Date,
  units: UnitSystem,
): ElevationCells {
  const none = { next24h: null, next3d: null, next7d: null };
  const cells = { ...none, type: null, temperatures: null, freezing: null };
  const { feet } = option;
  if (!forecast) return { feet, loaded: false, ...(limited && { limited }), ...cells };
  const { times } = forecast.hourly;
  const from = currentHour(times, now);
  // A forecast that doesn't reach the current hour is too old to say anything about today.
  if (from === null) return { feet, loaded: true, ...cells };
  const models = consensusOf(forecast);
  const week = windowFrom(times, from, WEEK_HOURS);
  const card = todaysCard(forecast, now);
  const degrees = (value: Value) => (value === null ? "–" : temperature(value, units));
  const known = card !== null && (card.lowF !== null || card.highF !== null);
  return {
    feet,
    loaded: true,
    next24h: averageSnow(models, windowFrom(times, from, SNOW_HOURS.next24h), units),
    next3d: averageSnow(models, windowFrom(times, from, SNOW_HOURS.next3d), units),
    next7d: averageSnow(models, week, units),
    type: typeWords(models, week),
    temperatures: known ? `${degrees(card.lowF)} / ${degrees(card.highF)}` : null,
    freezing: week.length > 0 ? freezingWords(models, times, week, feet) : null,
  };
}

/**
 * Today's wind: the middle wind in the daytime, and the day card's peak gust at the hour the models'
 * average gust is highest, as in the Areas table. Null when there is neither.
 */
export function windToday(
  forecast: ApiForecast,
  now: Date,
  units: UnitSystem = UNIT_SYSTEM,
): ByElevationView["wind"] {
  const { times } = forecast.hourly;
  const today = localDate(now, knownZone(forecast.point.timeZone));
  const hours = times.flatMap((t, i) => (t.startsWith(today) ? [i] : []));
  const models = consensusOf(forecast);
  const at = (i: number, kind: "wind" | "gust") => models.flatMap((m) => m.hours[i]?.[kind] ?? []);
  const winds = hours.flatMap((i) => {
    const hour = Number(times[i]!.slice(11, 13));
    const sent = at(i, "wind");
    return hour >= DAY_FROM && hour < DAY_TO && sent.length > 0 ? [median(sent)] : [];
  });
  const gust = todaysCard(forecast, now)?.gustMph ?? null;
  const covering = models.filter((m) => hours.every((i) => m.hours[i]?.gust != null));
  const averages = hours.map((i) => mean(covering.map((m) => m.hours[i]!.gust!)));
  const peak = hours[averages.indexOf(Math.max(...averages))];
  const when =
    covering.length > 0 && peak !== undefined
      ? ` at ${clockWords(Number(times[peak]!.slice(11, 13)))}`
      : "";
  if (winds.length === 0 && gust === null) return null;
  return {
    speed: winds.length > 0 ? speed(mean(winds), units) : null,
    gusts: gust === null ? null : `gusts ${speed(gust, units)}${when}`,
  };
}

/** The table's cells, in the elevations' order, and the wind from the first forecast that loaded. */
export function byElevation(
  forecasts: readonly ElevationForecast[],
  now: Date,
  units: UnitSystem = UNIT_SYSTEM,
): ByElevationView {
  const loaded = forecasts.flatMap(({ forecast }) => forecast ?? []);
  return {
    rows: forecasts.map((f) => cellsOf(f, now, units)),
    wind: loaded[0] ? windToday(loaded[0], now, units) : null,
  };
}

/**
 * The words under the table for the elevations with no forecast, or null. One the request limit held
 * back says so and when to try again; it never says the forecast didn't load.
 */
export function notLoadedText(
  view: ByElevationView,
  units: UnitSystem = UNIT_SYSTEM,
): string | null {
  const missing = view.rows.filter((row) => !row.loaded);
  const feet = (rows: ElevationCells[]) =>
    rows.map((row) => feetText(row.feet, units)).join(" and ");
  const failed = missing.filter((row) => !row.limited);
  const limited = missing.filter((row) => row.limited);
  const sentences: string[] = [];
  if (failed.length > 0) {
    sentences.push(`The forecast for ${feet(failed)} didn't load. Try again in a few minutes.`);
  }
  if (limited.length > 0) {
    // One window holds them all back, so the longest wait is the one that ends it.
    const waits = limited.flatMap((row) => row.limited?.retryAfterSeconds ?? []);
    const wait = waits.length > 0 ? Math.max(...waits) : null;
    sentences.push(`No forecast for ${feet(limited)} yet. ${tooManyRequestsText(wait)}`);
  }
  return sentences.length > 0 ? sentences.join(" ") : null;
}
