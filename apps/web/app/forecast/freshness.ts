// Domain for how fresh each part of the area page is (MEDI-756, docs/features/forecast-freshness.md): a
// source's date and time in the area's time zone, its age, and when it counts as old. Plain functions: no
// React, no fetch, no clock. freshness-line.tsx draws them.
import { formatTime } from "./time-text";

const MINUTE_MS = 60_000;
const HOUR_MS = 60 * MINUTE_MS;
const DAY_MS = 24 * HOUR_MS;

/** How many hours after its time each source is old (Medi's choice); null: at its own expiry time. */
export const OLD_AFTER_HOURS = {
  /** The forecast and the ensemble chances, counted from when Medi got them from Open-Meteo. */
  weather: 6,
  avalanche: null,
  /** The weather office's discussion, or Environment Canada's town forecast. */
  weatherOffice: 24,
  /** SNOTEL stations send one reading a day, so "Old:" means the next day's is late (MEDI-804). */
  snotelStation: 30,
  /** British Columbia's snow stations. */
  bcStation: 6,
  /** NOAA's snow analysis is for 12:00 UTC and comes out some hours later, so the next is out by then. */
  snowAnalysis: 36,
  aiSummary: 24,
  /** Reported avalanches are read once a day, and the API's own status counts 26 hours too (MEDI-913). */
  reports: 26,
  video: 36,
} as const;

export type Source = keyof typeof OLD_AFTER_HOURS;

/** A time and its words. The server writes the words, so the browser's first render can't differ. */
export interface TimeText {
  iso: string;
  /** "Thu, Dec 31, 2:17 AM MST". */
  text: string;
}

/** A source's time, ready to send to the browser, which works out the age. */
export interface Dated extends TimeText {
  /** When it becomes old, in milliseconds since 1970; null when it never does. */
  oldAt: number | null;
  /** When it expires, for a source that says so. */
  expires: TimeText | null;
}

export function dated(
  source: Source,
  iso: string,
  zone: string,
  expiresAt: string | null = null,
): Dated {
  const hours = OLD_AFTER_HOURS[source];
  const written = (at: string): TimeText => ({ iso: at, text: formatTime(at, zone) });
  const expiry = expiresAt === null ? null : Date.parse(expiresAt);
  return {
    ...written(iso),
    oldAt: hours === null ? expiry : Date.parse(iso) + hours * HOUR_MS,
    expires: expiresAt === null ? null : written(expiresAt),
  };
}

export function isOld({ oldAt }: Dated, now: number): boolean {
  return oldAt !== null && now > oldAt;
}

const count = (n: number, unit: string) => `${n} ${unit}${n === 1 ? "" : "s"} ago`;

/**
 * "12 minutes ago" under an hour, "3 hours ago" under two days, then "4 days ago". A reader's clock can be
 * a little slow, so a time up to an hour ahead of it is "just now"; further ahead gets no age.
 */
export function ageText(iso: string, now: number): string | null {
  const age = now - Date.parse(iso);
  if (!(age > -HOUR_MS)) return null;
  if (age < MINUTE_MS) return "just now";
  if (age < HOUR_MS) return count(Math.floor(age / MINUTE_MS), "minute");
  if (age < 2 * DAY_MS) return count(Math.floor(age / HOUR_MS), "hour");
  return count(Math.floor(age / DAY_MS), "day");
}

/** The ensemble chances' own time, or null when it is within an hour of the forecast's, or not known. */
export function chancesTime(
  iso: string | null,
  forecast: Dated | null,
  zone: string,
): Dated | null {
  if (iso === null) return null;
  if (forecast && Math.abs(Date.parse(iso) - Date.parse(forecast.iso)) <= HOUR_MS) return null;
  return dated("weather", iso, zone);
}
