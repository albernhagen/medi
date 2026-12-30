// Days 8 to 14 as chances and ranges, not single snow totals (MEDI-342; docs/features/
// long-range-chances.md). Forecast skill drops after a week: the models' average against SNOTEL
// water falls from 0.92 at day 0 to 0.56 at day 7. So past day 7 the page shows the ensembles'
// chance of 1″ or more and their 10th to 90th percentile range, and any snow total that reaches
// past day 7 is a low-to-high range. Pure rules only: no React and no clock; the page passes today.

import { length, lengthNumber, lengthRange, unitSuffix } from "../../lib/units";
import type { HourlyForecast } from "./forecast";
import { bandWords, type Band } from "./probabilities";

/** The last day a single snow total shows. Day 1 is today's local date. */
export const SKILL_DAYS = 7;

/** The one line the page shows when any day past day 7 is on it. */
export const SKILL_NOTE =
  "Forecast skill is low past a week, so days 8 to 14 show the ensembles' chance of 1″ or more and the range 8 in 10 runs fall in, not a single total.";

/** `date` plus `days`, as YYYY-MM-DD. Read in UTC so the server's time zone can't shift it. */
export function addDays(date: string, days: number): string {
  const d = new Date(`${date}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + days);
  return d.toISOString().slice(0, 10);
}

/**
 * The 7th date, counting `today` as day 1: day 7 ends at local midnight after it. Null when
 * `today` isn't a YYYY-MM-DD date, so no day counts as past it.
 */
export function lastSkillDate(today: string): string | null {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(today) || Number.isNaN(Date.parse(today))) return null;
  return addDays(today, SKILL_DAYS - 1);
}

/** Whether `date` is day 8 or later. */
export function isPastSkill(date: string, today: string): boolean {
  const last = lastSkillDate(today);
  return last !== null && date > last;
}

/**
 * How many of the first hours are inside days 1 to 7: the index of the first hour on day 8, or
 * every hour when none is. Hours before today count as inside.
 */
export function skillHours(times: string[], today: string): number {
  const last = lastSkillDate(today);
  if (last === null) return times.length;
  const past = times.findIndex((t) => t.slice(0, 10) > last);
  return past < 0 ? times.length : past;
}

/**
 * The hours with every snow total ending at `hours`: each model's running total and the models'
 * low, middle and high are null from then on, so their lines and readings stop at the end of day
 * 7. Every other series, such as temperature, water, wind and depth, is left whole.
 */
export function endSnowTotals(hourly: HourlyForecast, hours: number): HourlyForecast {
  if (hours >= hourly.times.length) return hourly;
  const cut = <T>(values: (T | null)[]) => values.map((v, i) => (i < hours ? v : null));
  return {
    ...hourly,
    models: hourly.models.map((m) => ({ ...m, snowTotal: cut(m.snowTotal) })),
    snowTotal: cut(hourly.snowTotal),
  };
}

/**
 * A snow total as a low-to-high range that never collapses to one number: "5–9″", "4.6–5.2″",
 * and "5.0–5.0″" only when the two are equal even in tenths. For totals that reach past day 7.
 * With `tenths`, both ends always have one decimal, as the charts' readings do: "1.0–4.0″".
 */
export function spanRange(low: number, high: number, tenths = false): string {
  if (!tenths && lengthNumber(low) !== lengthNumber(high)) return lengthRange(low, high);
  const t = { rounding: "tenths" } as const;
  return `${lengthNumber(low, t)}–${lengthNumber(high, t)}${unitSuffix()}`;
}

/**
 * A chance band at one hour past day 7 in words, each span a low-to-high range that never collapses
 * to one number: "Likely 3.1–7.0″". Null where the ensembles have no band.
 */
export const lateSnowWords = (band: Band | null) =>
  bandWords(
    band,
    (v) => length(v, { rounding: "tenths" }),
    (low, high) => spanRange(low, high, true),
  );
