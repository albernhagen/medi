// The forecast page's headline about the next storm (MEDI-297; docs/product/redesign.md, "Storm
// headline"). Pure functions over the hourly forecast the page already has: no React, no clock.
// The page passes `now`. Times are read as the API sends them, local to the point with their
// offset, so every weekday and part of the day is in the point's own time zone.

import { compassWord } from "./chart-geometry";
import {
  elevationUnit,
  fullTemperature,
  length,
  lengthNumber,
  lengthRange,
  measureIn,
  speed,
  UNIT_SYSTEM,
  type UnitSystem,
} from "../../lib/units";
import {
  dayName,
  listWords,
  mean,
  waterOver,
  type HourlyForecast,
  type ModelSeries,
} from "./forecast";
import { isPastSkill, spanRange } from "./long-range";
import { snowType, type SnowType } from "./snow-math";

/** An hour is snowy when more than half of the models that cover it have at least this, in inches. */
export const SNOWY_HOUR_INCHES = 0.05;
/** Dry hours a storm may pause for and still be one storm. */
export const STORM_GAP_HOURS = 6;
/** A storm whose highest model total is under this, in inches, is only a smaller snowfall. */
export const STORM_INCHES = 1;
/** How far ahead the headline looks. */
export const STORM_DAYS = 14;
/** The heaviest stretch the headline names, in hours. */
const HEAVIEST_HOURS = 6;

const HOUR_MS = 60 * 60 * 1000;

export interface Storm {
  /** Index of the first snowy hour counted: the current hour for a storm under way. */
  start: number;
  /** Index of the last snowy hour. */
  end: number;
  /** It is snowing in the current hour. */
  underWay: boolean;
  /** The 14 days end while it is still snowing, so `end` and the totals stop at that limit. */
  goesOn: boolean;
  /** Lowest, middle and highest model snow total over the storm's hours, in inches. */
  low: number;
  middle: number;
  high: number;
  /** The models' water over the storm differs by more than half of its middle value. */
  disagree: boolean;
  /** Models in consensus with a value for every hour of the storm: the ones its range uses. */
  reached: number;
  /** Models in consensus. */
  models: number;
  /** Index of the middle hour of the storm's heaviest six hours. */
  heaviest: number;
  /** What kind of snow it is, from the models with every hour (MEDI-426); null when none say. */
  type: SnowType | null;
}

export interface StormHeadline {
  /** The storm's total, timing and heaviest period, or "No storm in the next 14 days." */
  headline: string;
  /** Freezing level, peak gust and the low after the storm; null with no storm. */
  detail: string | null;
  /**
   * What kind of snow the storm brings, for the detail (MEDI-426). Null with no storm, and for one
   * that runs past day 7, which has no single total to explain (MEDI-342).
   */
  type: SnowType | null;
  /** The smaller snowfall before the storm and the next storm after it; null when neither. */
  more: string | null;
}

/** Index of the hour `now` falls in: the last hour starting at or before it, or -1 before them all. */
export function hourOf(times: string[], now: Date): number {
  let found = -1;
  times.forEach((t, i) => {
    if (Date.parse(t) <= now.getTime()) found = i;
  });
  return found;
}

/** More than half of the models with a snowfall value for the hour have at least 0.05 in. */
export function isSnowyHour(models: ModelSeries[], i: number): boolean {
  const covering = models
    .map((m) => m.hours[i]?.snowfall ?? null)
    .filter((v): v is number => v !== null);
  const snowy = covering.filter((v) => v >= SNOWY_HOUR_INCHES).length;
  return covering.length > 0 && snowy * 2 > covering.length;
}

/** Runs of snowy hours, joined across dry gaps of up to six hours, as [first, last] indexes. */
function snowyRuns(models: ModelSeries[], until: number): [number, number][] {
  const runs: [number, number][] = [];
  for (let i = 0; i < until; i++) {
    if (!isSnowyHour(models, i)) continue;
    const last = runs.at(-1);
    if (last && i - last[1] - 1 <= STORM_GAP_HOURS) last[1] = i;
    else runs.push([i, i]);
  }
  return runs;
}

function sumOver(values: (number | null)[]): number | null {
  let total = 0;
  for (const v of values) {
    if (v === null) return null;
    total += v;
  }
  return total;
}

/** The storm's numbers from the models in consensus, for its hours from `start` to `end`. */
function measure(
  models: ModelSeries[],
  start: number,
  end: number,
  underWay: boolean,
  goesOn: boolean,
  units: UnitSystem,
): Storm {
  const hours = Array.from({ length: end - start + 1 }, (_, k) => start + k);
  const snowOf = (m: ModelSeries) => sumOver(hours.map((i) => m.hours[i]?.snowfall ?? null));
  // A model that ends mid-storm has a total that is too low, so the range uses only the models with
  // every hour. With none, the range falls back to each model's hours that are there.
  const full = models.filter((m) => snowOf(m) !== null);
  const totals = full.length
    ? full.map((m) => snowOf(m)!)
    : models
        .map((m) => hours.reduce((sum, i) => sum + (m.hours[i]?.snowfall ?? 0), 0))
        .filter((v) => v > 0);
  const waters = full
    .map((m) => sumOver(hours.map((i) => m.hours[i]?.water ?? null)))
    .filter((v): v is number => v !== null);
  const waterMiddle = waters.length ? mean(waters) : 0;
  const disagree =
    waters.length >= 2 &&
    waterMiddle > 0 &&
    Math.max(...waters) - Math.min(...waters) > waterMiddle / 2;

  // Heaviest six hours, by the average snowfall of the models that cover each hour.
  const middleSnow = hours.map((i) => {
    const present = models
      .map((m) => m.hours[i]?.snowfall ?? null)
      .filter((v): v is number => v !== null);
    return present.length ? mean(present) : 0;
  });
  const width = Math.min(HEAVIEST_HOURS, hours.length);
  let best = 0;
  let bestSum = -1;
  for (let s = 0; s + width <= hours.length; s++) {
    const sum = middleSnow.slice(s, s + width).reduce((a, b) => a + b, 0);
    if (sum > bestSum) {
      best = s;
      bestSum = sum;
    }
  }
  const safe = totals.length ? totals : [0];
  return {
    start,
    end,
    underWay,
    goesOn,
    low: Math.min(...safe),
    middle: mean(safe),
    high: Math.max(...safe),
    disagree,
    reached: full.length,
    models: models.length,
    heaviest: start + best + Math.floor((width - 1) / 2),
    type: snowType(
      full.map((m) => ({
        snow: snowOf(m)!,
        snowWater: waterOver(m, hours, "snowWater"),
        rainWater: waterOver(m, hours, "rainWater"),
      })),
      units,
    ),
  };
}

/**
 * Every storm and smaller snowfall from the current hour to 14 days ahead, in order, by the models
 * in consensus. One already under way counts from the current hour. `units` is for the snow type's line.
 */
export function findStorms(
  hourly: HourlyForecast,
  now: Date,
  units: UnitSystem = UNIT_SYSTEM,
): Storm[] {
  const models = hourly.models.filter((m) => m.inConsensus);
  const current = hourOf(hourly.times, now);
  const from = Math.max(0, current);
  const limit = now.getTime() + STORM_DAYS * 24 * HOUR_MS;
  const until = hourly.times.findIndex((t) => Date.parse(t) >= limit);
  const storms: Storm[] = [];
  const stop = until < 0 ? hourly.times.length : until;
  // Snow in the hours just past the limit joins a storm that reaches the limit's last hours.
  const snowsPast = (last: number) => {
    for (let i = stop; i < hourly.times.length && i - last - 1 <= STORM_GAP_HOURS; i++) {
      if (isSnowyHour(models, i)) return true;
    }
    return false;
  };
  for (const [first, last] of snowyRuns(models, stop)) {
    if (last < from) continue;
    // A storm paused at the current hour counts from its next snowy hour.
    let start = Math.max(first, from);
    while (!isSnowyHour(models, start)) start++;
    const underWay = current >= 0 && start === current;
    storms.push(measure(models, start, last, underWay, snowsPast(last), units));
  }
  return storms;
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

function dayBefore(date: string): string {
  const d = new Date(`${date}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() - 1);
  return d.toISOString().slice(0, 10);
}

function daysBetween(a: string, b: string): number {
  return Math.round((Date.parse(`${b}T00:00:00Z`) - Date.parse(`${a}T00:00:00Z`)) / (24 * HOUR_MS));
}

interface DayPart {
  /** "Friday". */
  day: string;
  /** "morning", "afternoon", "evening" or "overnight". */
  part: string;
  /** " (Jan 14)" for a day a week or more away, else "". */
  date: string;
}

/**
 * The weekday and part of the day of a local time. Morning is 5 to 11 AM, afternoon 12 to 4 PM,
 * evening 5 to 9 PM and overnight 10 PM to 4 AM, named for the evening before. A day a week or more
 * after `today` adds its date, since its weekday comes round again.
 */
function dayPart(time: string, today: string): DayPart {
  const hour = Number(time.slice(11, 13));
  let date = time.slice(0, 10);
  let part: string;
  if (hour < 5) {
    date = dayBefore(date);
    part = "overnight";
  } else if (hour < 12) part = "morning";
  else if (hour < 17) part = "afternoon";
  else if (hour < 22) part = "evening";
  else part = "overnight";
  const away = daysBetween(today, date) >= 7;
  return {
    day: dayName(date),
    part,
    date: away ? ` (${MONTHS[Number(date.slice(5, 7)) - 1]} ${Number(date.slice(8, 10))})` : "",
  };
}

const words = (p: DayPart) => `${p.day} ${p.part}${p.date}`;

/** "Friday evening", or "Thursday morning (Jan 14)" a week or more after `today`. */
export function partOfDay(time: string, today: string): string {
  return words(dayPart(time, today));
}

/** "from Friday evening to Sunday morning", "Sunday morning to evening", or "Friday evening". */
function spanWords(start: DayPart, end: DayPart): string {
  if (words(start) === words(end)) return words(start);
  if (start.day === end.day && start.date === end.date) {
    return `${start.day} ${start.part} to ${end.part}${end.date}`;
  }
  return `from ${words(start)} to ${words(end)}`;
}

/**
 * "6–11″", or "about 6″" when both ends round the same. Inches as people say them: one decimal
 * under 1 inch, whole inches above. A storm with any hour past day 7 is always a low-to-high range,
 * never one number (MEDI-342): "4.6–5.2″".
 */
export function rangeWords(
  storm: Storm,
  pastWeek = false,
  units: UnitSystem = UNIT_SYSTEM,
): string {
  if (pastWeek) return spanRange(storm.low, storm.high, units);
  const system = { system: units };
  const low = lengthNumber(storm.low, system);
  const high = lengthNumber(storm.high, system);
  return low === high
    ? `about ${length(storm.high, system)}`
    : lengthRange(storm.low, storm.high, system);
}

function capitalize(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

function writer(hourly: HourlyForecast, now: Date, units: UnitSystem) {
  const current = Math.max(0, hourOf(hourly.times, now));
  const today = hourly.times[current]?.slice(0, 10) ?? "";
  const at = (i: number) => dayPart(hourly.times[i]!, today);
  const part = (i: number) => words(at(i));
  /** The storm has an hour past day 7. */
  const pastWeek = (storm: Storm) =>
    isPastSkill(hourly.times[storm.end]?.slice(0, 10) ?? "", today);
  /** The storm's total: a range that never collapses when it reaches past day 7 (MEDI-342). */
  const range = (storm: Storm) => rangeWords(storm, pastWeek(storm), units);
  /**
   * "from Friday evening to Sunday morning", "Friday evening", or "now through Sunday morning". A
   * storm the 14 days cut short gives no end: "from Friday evening, still snowing when the 14 days
   * end".
   */
  const when = (storm: Storm) => {
    if (storm.goesOn) {
      const from = storm.underWay ? "now" : `from ${part(storm.start)}`;
      return `${from}, still snowing when the ${STORM_DAYS} days end`;
    }
    return storm.underWay
      ? `now through ${part(storm.end)}`
      : spanWords(at(storm.start), at(storm.end));
  };
  /** ", 3 of 6 models reach it" when fewer than all do. */
  const reach = (storm: Storm) =>
    storm.reached > 0 && storm.reached < storm.models
      ? `, ${storm.reached} of ${storm.models} models reach it`
      : "";
  return { part, when, reach, range, pastWeek };
}

function detailSentence(
  hourly: HourlyForecast,
  storm: Storm,
  elevationFeet: number,
  part: (i: number) => string,
  units: UnitSystem,
): string | null {
  const models = hourly.models.filter((m) => m.inConsensus);
  const hours = Array.from({ length: storm.end - storm.start + 1 }, (_, k) => storm.start + k);
  const parts: string[] = [];

  // The highest freezing level any model gives in each hour, against the point's elevation. It is
  // named as the freezing level, not a snow level or rain: snow often falls some way below it.
  const levels = hours.map((i) => {
    const present = models
      .map((m) => m.hours[i]?.freezingLevel ?? null)
      .filter((v): v is number => v !== null);
    return present.length ? Math.max(...present) : null;
  });
  const highest = levels.filter((v): v is number => v !== null);
  if (highest.length) {
    const reaches = levels.findIndex((v) => v !== null && v > elevationFeet);
    if (reaches >= 0) {
      parts.push(`freezing level rises above this elevation on ${part(hours[reaches]!)}`);
    } else {
      const top = Math.max(...highest);
      const level = measureIn("elevation", top, units);
      const steps = units === "metric" ? { coarse: 200, fine: 50 } : { coarse: 500, fine: 100 };
      const rounded = Math.ceil(level / steps.coarse) * steps.coarse;
      const height =
        rounded < measureIn("elevation", elevationFeet, units)
          ? rounded
          : Math.ceil(level / steps.fine) * steps.fine;
      parts.push(
        `freezing level stays below ${height.toLocaleString("en-US")} ${elevationUnit(units)}`,
      );
    }
  }

  // The highest middle gust across the models, and which way the wind blows from then.
  let gustAt = -1;
  for (const i of hours) {
    const g = hourly.gust[i] ?? null;
    if (g !== null && (gustAt < 0 || g > hourly.gust[gustAt]!)) gustAt = i;
  }
  if (gustAt >= 0) {
    const direction = hourly.direction[gustAt] ?? null;
    const from = direction === null ? "" : ` from the ${compassWord(direction)}`;
    parts.push(`gusts reach ${speed(hourly.gust[gustAt]!, units)}${from}`);
  }

  // The coldest middle temperature in the 24 hours after the storm's last snowy hour.
  const after = hourly.temperature
    .slice(storm.end + 1, storm.end + 25)
    .map((t) => t?.middle ?? null)
    .filter((v): v is number => v !== null);
  if (after.length) parts.push(`the low after it is ${fullTemperature(Math.min(...after), units)}`);

  return parts.length ? `${capitalize(listWords(parts))}.` : null;
}

/**
 * The three lines about the next storm: the first storm with a model total of 1 in or more in the
 * next 14 days. The detail sentence adds the freezing level, gust and the low after it; the quiet line, any
 * smaller snowfall before it and the next storm after it.
 */
export function stormHeadline(
  hourly: HourlyForecast,
  elevationFeet: number,
  now: Date,
  units: UnitSystem = UNIT_SYSTEM,
): StormHeadline {
  const storms = findStorms(hourly, now, units);
  const { part, when, reach, range, pastWeek } = writer(hourly, now, units);
  const index = storms.findIndex((s) => s.high >= STORM_INCHES);
  if (index < 0) {
    const next = storms[0];
    return {
      headline: `No storm in the next ${STORM_DAYS} days.`,
      detail: null,
      type: null,
      more: next ? `Next snow: ${range(next)} ${when(next)}${reach(next)}.` : null,
    };
  }

  const storm = storms[index]!;
  const start = part(storm.start);
  const end = part(storm.end);
  const heavy = part(storm.heaviest);
  const timing =
    storm.underWay && !storm.goesOn
      ? `Snowing now: ${range(storm)} through ${end}`
      : storm.underWay
        ? `Snowing now: ${range(storm)} in the next ${STORM_DAYS} days, still snowing when they end`
        : capitalize(`${range(storm)} ${when(storm)}`);
  const heaviest = heavy === start && heavy === end ? "" : `, heaviest ${heavy}`;
  const disagree = storm.disagree ? ", but the models disagree on how much" : "";

  const more: string[] = [];
  const before = storms.slice(0, index)[0];
  if (before) more.push(`Before it: ${range(before)} ${when(before)}${reach(before)}.`);
  const next = storms.slice(index + 1).find((s) => s.high >= STORM_INCHES);
  if (next) more.push(`Next storm: ${range(next)} ${when(next)}${reach(next)}.`);

  return {
    headline: `${timing}${heaviest}${disagree}.`,
    detail: detailSentence(hourly, storm, elevationFeet, part, units),
    type: pastWeek(storm) ? null : storm.type,
    more: more.length ? more.join(" ") : null,
  };
}
