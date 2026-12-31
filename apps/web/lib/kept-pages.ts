// The kept pages' names and rules (MEDI-651, ADR-0328), with no browser or React in them, so the server
// and the unit tests read them too. In the installed app the service worker, public/sw.js, keeps the
// last loaded Areas page and forecasts and shows them when there is no signal.
import { dayIn } from "./no-new-forecast";

/** The stores, as public/sw.js names them. Nothing is kept until the page makes the files' one. */
export const KEPT_PAGES = "medi-pages";
export const KEPT_FILES = "medi-files";

/** The header proxy.ts sets on every page: whose session it was made for, or NO_ACCOUNT. */
export const ACCOUNT_HEADER = "x-medi-account";
export const NO_ACCOUNT = "none";

/** Whether a rating kept from earlier is over. One with no end, or one Medi can't read, is. */
export function isOver(until: string | null | undefined, at: number): boolean {
  const end = Date.parse(until ?? "");
  return Number.isNaN(end) || end <= at;
}

const DAY_MS = 24 * 60 * 60_000;

/**
 * How many midnights have passed since a kept page was loaded, on the clock of `zone`, or of the
 * device without one Medi can read. 0 is still the day it was loaded, when its "today" is right.
 */
export function daysSince(loadedAt: number, now: number, zone?: string): number {
  const day = (at: number, inZone?: string) =>
    Date.parse(dayIn(new Date(at).toISOString(), inZone));
  const days = (day(now, zone) - day(loadedAt, zone)) / DAY_MS;
  return Number.isNaN(days) ? (day(now) - day(loadedAt)) / DAY_MS : days;
}

const WEEK_MS = 6 * DAY_MS;

/**
 * "No connection. Showing the forecast loaded Tue 6:55 PM.", in the device's own time zone unless
 * one is given. After 6 days the weekday alone could mean two days, so the date is there too.
 */
export function keptText({
  at,
  now,
  slow,
  what,
  timeZone,
}: {
  at: number;
  now: number;
  slow: boolean;
  what: "forecast" | "forecasts";
  timeZone?: string;
}): string {
  const day =
    now - at < WEEK_MS
      ? ({ weekday: "short" } as const)
      : ({ weekday: "short", month: "short", day: "numeric" } as const);
  const time = new Date(at)
    .toLocaleString("en-US", {
      ...day,
      hour: "numeric",
      minute: "2-digit",
      ...(timeZone ? { timeZone } : {}),
    })
    .replaceAll("\u202f", " ");
  return `${slow ? "Slow connection" : "No connection"}. Showing the ${what} loaded ${time}.`;
}
