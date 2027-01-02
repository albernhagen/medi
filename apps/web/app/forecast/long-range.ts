// How a storm's total is written when the storm runs past day 7 (MEDI-342; storm.ts,
// docs/features/long-range-chances.md): always a low-to-high range, never one number. The charts and
// the day cards treat all 14 days alike (MEDI-619). Pure rules only: no React and no clock; the page
// passes today.

import {
  lengthNumber,
  lengthRange,
  tenthsRange,
  UNIT_SYSTEM,
  type UnitSystem,
} from "../../lib/units";

/** The last day a storm's total can be one number. Day 1 is today's local date. */
const SKILL_DAYS = 7;

/** `date` plus `days`, as YYYY-MM-DD. Read in UTC so the server's time zone can't shift it. */
export function addDays(date: string, days: number): string {
  const d = new Date(`${date}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + days);
  return d.toISOString().slice(0, 10);
}

/**
 * Whether `date` is day 8 or later, counting `today` as day 1. False when `today` isn't a
 * YYYY-MM-DD date.
 */
export function isPastSkill(date: string, today: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(today) || Number.isNaN(Date.parse(today))) return false;
  return date > addDays(today, SKILL_DAYS - 1);
}

/**
 * A snow total as a low-to-high range that never collapses to one number: "5–9″", "4.6–5.2″",
 * and "5.0–5.0″" only when the two are equal even in tenths.
 */
export function spanRange(low: number, high: number, units: UnitSystem = UNIT_SYSTEM): string {
  const system = { system: units };
  return lengthNumber(low, system) === lengthNumber(high, system)
    ? tenthsRange(low, high, units)
    : lengthRange(low, high, system);
}
