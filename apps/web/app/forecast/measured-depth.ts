// Domain for the forecast page's measured snow depth (MEDI-192): the API's GET /snow/depth answer
// (docs/features/snow-depth.md), when to ask for it and what the section shows. The depths are
// measured at the nearest SNOTEL station, the USDA's automatic mountain snow stations. Pure
// functions only: no React, no fetch, no clock.

import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import { length, lengthNumber } from "../../lib/units";
import { linearScale, niceDomain } from "./chart-geometry";
import type { ForecastState } from "./forecast";
import type { RateLimited } from "../../lib/rate-limit";

/** The API's furthest station, in miles; the page says it in the no-station sentence. */
export const MAX_STATION_MILES = 25;
/** How many days back the change line compares the newest reading with. */
export const CHANGE_DAYS = 7;

export interface ApiSnowStation {
  id: string;
  name: string;
  /** Feet. */
  elevation: number;
  /** Miles from the asked point, in a straight line, one decimal. */
  distance: number;
  /** The station's page on the NRCS site (https only). */
  url: string;
}

export interface ApiSnowDay {
  /** The station's local date, "2026-12-26". */
  date: string;
  /** Inches, or null when there is no reading: never 0 for a missing day. */
  depth: number | null;
}

export interface ApiSnowDepth {
  station: ApiSnowStation;
  /** Oldest first, ending on the station's today. */
  days: ApiSnowDay[];
}

// "no_station": no station within 25 miles. "unavailable": anything else.
export type SnowDepthFailure = "no_station" | "unavailable";

export type SnowDepthResult =
  { ok: true; depth: ApiSnowDepth } | { ok: false; failure: SnowDepthFailure } | RateLimited;

/** Port: where the measured snow depth comes from. lib/medi-api-client.ts is the adapter. */
export interface SnowDepthSource {
  getSnowDepth(coordinates: Coordinates): Promise<SnowDepthResult>;
}

/** Only a US point asks: SNOTEL is a US network, so a Canadian or unknown point makes no call. */
export function asksSnowDepth(state: ForecastState): boolean {
  return state.status === "ready" && state.forecast.point.countryCode.toUpperCase() === "US";
}

/** The depth for the typed point, or null when the page has no section for it. */
export async function lookUpSnowDepth(
  state: ForecastState,
  source: SnowDepthSource,
): Promise<SnowDepthResult | null> {
  if (!asksSnowDepth(state)) return null;
  const parsed = parseCoordinates(state.input);
  if (!parsed.ok) return null;
  return source.getSnowDepth(parsed.coordinates);
}

// --- What the section shows ---

/** Chart height in px, the space above the top gridline for its label, and the viewBox width. */
export const CHART_HEIGHT = 160;
const CHART_TOP = 24;
const CHART_BOTTOM = CHART_HEIGHT - 2;
/** Each day is this many viewBox units wide; the SVG stretches sideways to the column. */
export const DAY_UNITS = 10;

export interface DepthBar {
  /** Left edge and width in viewBox units. */
  x: number;
  width: number;
  /** Top of the bar in px from the chart's top; the bar runs down to the 0 line. */
  y: number;
}

export interface DepthChartView {
  /** viewBox width: the number of days times DAY_UNITS. */
  width: number;
  height: number;
  /** The 0 line's y in px. */
  bottom: number;
  /** One per day with a reading. A missing day has none, so it shows as a gap. */
  bars: DepthBar[];
  /** Gridlines above 0, in px from the top; the top one carries the unit. */
  grid: { y: number; label: string }[];
  /** Date labels under the chart: `left` in percent of the width. */
  dates: { left: number; text: string }[];
}

export interface SnowDayRow {
  /** "Sat, Dec 26". */
  day: string;
  /** "44″", or "No reading". */
  depth: string;
}

export interface MeasuredDepthView {
  /** "Red Mountain Pass SNOTEL". */
  station: string;
  /** "0.5 miles away at 11,060 ft, 62 ft below this point". */
  where: string;
  url: string;
  /** "44″ on Sat, Dec 26"; null when none of the days has a reading. */
  latest: { depth: string; day: string } | null;
  /** "Up 3″ in 7 days"; null when either day has no reading. */
  change: string | null;
  /** Null when no day has a reading: there is nothing to draw. */
  chart: DepthChartView | null;
  rows: SnowDayRow[];
}

const whole = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 });
const tenths = new Intl.NumberFormat("en-US", { maximumFractionDigits: 1 });

/** The date as a UTC day, so the server's own zone can't move it; null when it isn't a date. */
function dayOf(date: string): Date | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date);
  if (!match) return null;
  return new Date(Date.UTC(Number(match[1]), Number(match[2]) - 1, Number(match[3])));
}

/** "Sat, Dec 26". */
export function dayText(date: string): string {
  const day = dayOf(date);
  if (!day) return date;
  return new Intl.DateTimeFormat("en-US", {
    weekday: "short",
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  }).format(day);
}

/** "Dec 26", for the chart's date labels. */
function shortDate(date: string): string {
  const day = dayOf(date);
  if (!day) return date;
  return new Intl.DateTimeFormat("en-US", {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  }).format(day);
}

const WHOLE = { rounding: "whole" } as const;

/** "44″": SNOTEL reports whole inches, so the page shows them. */
export function inchesText(depth: number): string {
  return length(depth, WHOLE);
}

/** "Up 3″ in 7 days", "Down 2″ in 7 days" or "No change in 7 days". */
export function changeText(from: number, to: number): string {
  const diff = Math.round(to) - Math.round(from);
  if (diff === 0) return `No change in ${CHANGE_DAYS} days`;
  return `${diff > 0 ? "Up" : "Down"} ${inchesText(Math.abs(diff))} in ${CHANGE_DAYS} days`;
}

/** "Red Mountain Pass SNOTEL": the network's name added unless the station's name has it. */
export function stationName(name: string): string {
  return /\bSNOTEL\b/i.test(name) ? name : `${name} SNOTEL`;
}

/** "0.5 miles away", "1 mile away". */
export function distanceText(distance: number): string {
  const miles = Number(distance.toFixed(1));
  return `${tenths.format(miles)} ${miles === 1 ? "mile" : "miles"} away`;
}

/** "0.5 miles away at 11,060 ft, 62 ft below this point". */
export function whereText(station: ApiSnowStation, pointElevationFeet: number): string {
  const elevation = Math.round(station.elevation);
  const gap = elevation - Math.round(pointElevationFeet);
  const relative =
    gap === 0
      ? "at the same elevation as this point"
      : `${whole.format(Math.abs(gap))} ft ${gap > 0 ? "above" : "below"} this point`;
  return `${distanceText(station.distance)} at ${whole.format(elevation)} ft, ${relative}`;
}

/**
 * Up to four date labels, a week apart, counted back from the newest day so it is always labelled.
 * At 360 px a week is about 59 px, room for "Dec 26" at 14 px, so they fit every width. The newest
 * label reaches past its narrow day into the scale's gutter, which has room for it. The first
 * days get no label: centred there, it would hang off the left edge.
 */
function dateLabels(days: ApiSnowDay[]): DepthChartView["dates"] {
  const labels: DepthChartView["dates"] = [];
  const count = days.length;
  for (let i = count - 1; i >= 2; i -= CHANGE_DAYS) {
    labels.unshift({
      left: Math.round(((i + 0.5) / count) * 1000) / 10,
      text: shortDate(days[i]!.date),
    });
  }
  return labels;
}

/** The chart: a white bar from 0 up to each day's depth, none for a missing day. Scale from 0. */
export function depthChart(days: ApiSnowDay[]): DepthChartView | null {
  const depths = days.flatMap((d) => (d.depth === null ? [] : [d.depth]));
  if (depths.length === 0) return null;
  const { domain, ticks } = niceDomain(0, Math.max(10, ...depths), 3);
  const scale = linearScale(domain, [CHART_BOTTOM, CHART_TOP]);
  const y = (value: number) => Math.round(scale(value) * 10) / 10;
  const top = ticks[ticks.length - 1];
  return {
    width: days.length * DAY_UNITS,
    height: CHART_HEIGHT,
    bottom: CHART_BOTTOM,
    bars: days.flatMap((d, i) =>
      d.depth === null ? [] : [{ x: i * DAY_UNITS, width: DAY_UNITS, y: y(d.depth) }],
    ),
    grid: ticks
      .filter((t) => t > 0)
      .map((t) => ({ y: y(t), label: t === top ? length(t, WHOLE) : lengthNumber(t, WHOLE) })),
    dates: dateLabels(days),
  };
}

/** Everything the section writes and draws, from the API's answer and the point's elevation. */
export function measuredDepthView(
  depth: ApiSnowDepth,
  pointElevationFeet: number,
): MeasuredDepthView {
  const { days, station } = depth;
  let newest = -1;
  for (let i = days.length - 1; i >= 0; i--) {
    if (days[i]!.depth !== null) {
      newest = i;
      break;
    }
  }
  const latestDay = newest >= 0 ? days[newest]! : null;
  const earlier = newest >= CHANGE_DAYS ? days[newest - CHANGE_DAYS]! : null;
  return {
    station: stationName(station.name),
    where: whereText(station, pointElevationFeet),
    url: station.url,
    latest:
      latestDay && latestDay.depth !== null
        ? { depth: inchesText(latestDay.depth), day: dayText(latestDay.date) }
        : null,
    change:
      latestDay?.depth != null && earlier?.depth != null
        ? changeText(earlier.depth, latestDay.depth)
        : null,
    chart: depthChart(days),
    rows: days.map((d) => ({
      day: dayText(d.date),
      depth: d.depth === null ? "No reading" : inchesText(d.depth),
    })),
  };
}
