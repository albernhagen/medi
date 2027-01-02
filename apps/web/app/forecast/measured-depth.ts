// Domain for a snow station's 30-day depth chart (MEDI-192), which opens under its row in the
// forecast page's station table (MEDI-306): the API's GET /snow/depth answer
// (docs/features/snow-depth.md) and what the chart and its words show. The depths are measured at a
// SNOTEL station, one of the USDA's automatic mountain snow stations. Pure functions only: no
// React, no fetch, no clock.

import type { Coordinates } from "../../lib/coordinates";
import {
  distance,
  elevation,
  elevationUnit,
  length,
  measureIn,
  tickLabel,
  UNIT_SYSTEM,
  unitSuffix,
  type UnitSystem,
} from "../../lib/units";
import { linearScale } from "./chart-geometry";
import { depthDomain } from "./stake";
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

/** SNOTEL is a US network, so what names a SNOTEL station shows only for a US point. */
export function asksSnowDepth(state: ForecastState): boolean {
  return state.status === "ready" && state.forecast.point.countryCode.toUpperCase() === "US";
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

/** "44″": SNOTEL reports whole inches, so the page shows them. In metric, "112 cm". */
export function depthText(inches: number, system: UnitSystem = UNIT_SYSTEM): string {
  return length(inches, { system, rounding: "whole" });
}

/**
 * "Up 3″ in 7 days", "Down 2″ in 7 days" or "No change in 7 days": the difference of the two whole depths
 * the page shows, in inches or centimetres.
 */
export function changeText(from: number, to: number, system: UnitSystem = UNIT_SYSTEM): string {
  const shown = (inches: number) => Math.round(measureIn("snow", inches, system));
  const diff = shown(to) - shown(from);
  if (diff === 0) return `No change in ${CHANGE_DAYS} days`;
  return `${diff > 0 ? "Up" : "Down"} ${Math.abs(diff)}${unitSuffix({ system })} in ${CHANGE_DAYS} days`;
}

/** "Red Mountain Pass SNOTEL": the network's name added unless the station's name has it. */
export function stationName(name: string): string {
  return /\bSNOTEL\b/i.test(name) ? name : `${name} SNOTEL`;
}

/** "0.5 miles away", "1 mile away", or "0.8 km away" in metric. */
export function distanceText(miles: number, units: UnitSystem = UNIT_SYSTEM): string {
  if (units === "metric") return `${distance(miles, units)} away`;
  const shown = Number(miles.toFixed(1));
  return `${tenths.format(shown)} ${shown === 1 ? "mile" : "miles"} away`;
}

/** "0.5 miles away at 11,060 ft, 62 ft below this point". The gap is between the two heights as shown. */
export function whereText(
  station: ApiSnowStation,
  pointElevationFeet: number,
  units: UnitSystem = UNIT_SYSTEM,
): string {
  const shown = (feet: number) => Math.round(measureIn("elevation", feet, units));
  const gap = shown(station.elevation) - shown(pointElevationFeet);
  const relative =
    gap === 0
      ? "at the same elevation as this point"
      : `${Math.abs(gap).toLocaleString("en-US")} ${elevationUnit(units)} ${gap > 0 ? "above" : "below"} this point`;
  return `${distanceText(station.distance, units)} at ${elevation(station.elevation, units)}, ${relative}`;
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
export function depthChart(
  days: ApiSnowDay[],
  system: UnitSystem = UNIT_SYSTEM,
): DepthChartView | null {
  const depths = days.flatMap((d) => (d.depth === null ? [] : [d.depth]));
  if (depths.length === 0) return null;
  const { domain, ticks } = depthDomain(depths, system);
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
      .map((t) => ({ y: y(t), label: tickLabel(t, t === top, { system }) })),
    dates: dateLabels(days),
  };
}

/** Everything the section writes and draws, from the API's answer and the point's elevation. */
export function measuredDepthView(
  depth: ApiSnowDepth,
  pointElevationFeet: number,
  units: UnitSystem = UNIT_SYSTEM,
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
    where: whereText(station, pointElevationFeet, units),
    url: station.url,
    latest:
      latestDay && latestDay.depth !== null
        ? { depth: depthText(latestDay.depth, units), day: dayText(latestDay.date) }
        : null,
    change:
      latestDay?.depth != null && earlier?.depth != null
        ? changeText(earlier.depth, latestDay.depth, units)
        : null,
    chart: depthChart(days, units),
    rows: days.map((d) => ({
      day: dayText(d.date),
      depth: d.depth === null ? "No reading" : depthText(d.depth, units),
    })),
  };
}
