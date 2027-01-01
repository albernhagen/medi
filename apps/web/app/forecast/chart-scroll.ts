// Pure rules for swiping the hourly charts sideways on a phone (MEDI-916): which hours are on screen,
// where a swipe comes to rest and what brings a chosen hour into view. No React and no browser, so all
// of it is unit tested. chart-scroller.tsx moves the charts.

import { dayCells } from "./stake";

/** The hours on screen, out of all the charts have. `first` is a whole hour once a scroll stops. */
export interface HourWindow {
  first: number;
  /** How many hours fit on the screen. */
  hours: number;
  total: number;
}

/** `first` kept where the screen is full of hours. */
export function clampFirst(first: number, { hours, total }: Omit<HourWindow, "first">): number {
  return Math.max(0, Math.min(first, total - hours));
}

/** The edges with hours beyond them, as `data-cut` says it: "", "start", "end" or "start end". */
export function cutWords({ first, hours, total }: HourWindow): string {
  // Less than half an hour off an end is at it: a glide slows down over its last pixels.
  return [first >= 0.5 ? "start" : "", first + hours <= total - 0.5 ? "end" : ""]
    .filter(Boolean)
    .join(" ");
}

/** How far past a chosen hour at the edge the charts scroll, so the slider's thumb can go on. */
const MARGIN_HOURS = 24;

/**
 * The first hour on screen once `hour` is chosen. An hour inside the screen moves nothing. One at an
 * edge with more beyond it, or past it, comes in with a day to spare.
 */
export function bringIntoView(hour: number, window: HourWindow): number {
  const { first, hours } = window;
  if (hour <= first) return clampFirst(hour - MARGIN_HOURS, window);
  if (hour >= first + hours - 1) return clampFirst(hour - hours + 1 + MARGIN_HOURS, window);
  return first;
}

/** The first hour on screen that puts `date` in the middle, or 0 without that date. */
export function firstShowing(
  times: string[],
  date: string | null,
  size: Omit<HourWindow, "first">,
): number {
  const day = dayCells(times).find((cell) => cell.date === date);
  return day ? clampFirst(Math.round(day.first + day.count / 2 - size.hours / 2), size) : 0;
}

/** The chosen hour, or the nearest one on screen: where the slider's thumb stands. */
export function nearestShown(hour: number, { first, hours }: HourWindow): number {
  return Math.max(first, Math.min(hour, first + hours - 1));
}

/**
 * The hour a key moves the slider to, or null for a key it doesn't use. It starts from the thumb and
 * isn't held to the hours on screen: Home and End are the forecast's first and last hour.
 */
export function keyedHour(key: string, hour: number, window: HourWindow): number | null {
  const from = nearestShown(hour, window);
  // A tenth of the slider, as browsers do.
  const page = Math.max(1, Math.round(window.hours / 10));
  const to = {
    ArrowRight: from + 1,
    ArrowUp: from + 1,
    ArrowLeft: from - 1,
    ArrowDown: from - 1,
    PageUp: from + page,
    PageDown: from - page,
    Home: 0,
    End: window.total - 1,
  }[key];
  return to === undefined ? null : Math.max(0, Math.min(to, window.total - 1));
}

/** How fast a glide slows down: after this many ms, 37% of the way is left. */
const GLIDE_MS = 325;
/** The fastest lift that counts, in px per ms: one swipe crosses about three screens. */
const FASTEST = 3;
/** Only this last stretch of a swipe counts for its speed, in ms, so a finger that rested throws nothing. */
export const SPEED_MS = 100;

/**
 * Where the charts come to rest, in whole hours, after a finger lifts at `first` moving at `speed` px
 * per ms. A finger that moves right shows earlier hours.
 */
export function restAfter(speed: number, pxPerHour: number, window: HourWindow): number {
  const held = Math.max(-FASTEST, Math.min(FASTEST, speed));
  return clampFirst(Math.round(window.first - (held * GLIDE_MS) / pxPerHour), window);
}

/** How much of a glide's way is left after `ms`, from 1 to 0. */
export const glideLeft = (ms: number) => Math.exp(-Math.max(0, ms) / GLIDE_MS);

/** The track's shift for `first` hours off screen: a share of its own width, whatever that is. */
export function trackShift(first: number, total: number): string {
  return `translateX(${Number(((-100 * first) / total).toFixed(4))}%)`;
}
