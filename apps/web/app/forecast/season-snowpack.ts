// Domain for the forecast page's season snowpack (MEDI-476): the API's GET /snow/season answer
// (docs/features/snowpack-normals.md), when to ask for it, and what the line near the top, the
// section and its chart show. The figures are snow water equivalent, the water held in the snow,
// never depth. Pure functions only: no React, no fetch, no clock.

import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import {
  length,
  measureFrom,
  spokenLengths,
  tickLabel,
  UNIT_SYSTEM,
  type UnitSystem,
} from "../../lib/units";
import { bandPath, linearScale, linePath, roundDomain, type Point } from "./chart-geometry";
import type { ForecastState, Value } from "./forecast";
import { dayText, stationName, whereText, type ApiSnowStation } from "./measured-depth";

/** The API's furthest station, in miles; the page says it in the no-station sentence. */
export const SEASON_MAX_STATION_MILES = 50;
/** Under this normal, in inches, a percent means little, so the page shows none. */
export const MIN_NORMAL_INCHES = 1;

/** The networks a station can belong to, as the API names them. */
export type SeasonNetwork = "SNOTEL" | "BC snow station" | "AB snow station";

export interface ApiSeasonStation extends ApiSnowStation {
  network: SeasonNetwork;
}

/** The water now against normal, in inches. */
export interface ApiSeasonSummary {
  /** The station's local date, "2026-12-29". */
  date: string;
  water: number;
  normal: number;
  /** A whole number; null when the normal is too small to compare with. */
  percentOfNormal: number | null;
  usualPeak: { water: number; month: number; day: number } | null;
  percentOfPeak: number | null;
}

/** One day of the season, in inches; null when missing, never 0. */
export interface ApiSeasonDay {
  date: string;
  water: Value;
  normal: Value;
  p10: Value;
  p90: Value;
  lowest: Value;
  highest: Value;
}

export interface ApiPastSeason {
  /** The year the season ends in. */
  season: number;
  /** "2025-26". */
  label: string;
  /** One value a day from its October 1 to September 30; null when missing. */
  water: Value[];
  highestPeak: boolean;
  lowestPeak: boolean;
}

export interface ApiSnowSeason {
  station: ApiSeasonStation;
  summary: ApiSeasonSummary;
  /** What the median covers: a span of years ("1991-2020"), or every year on record and how many. */
  normal: { period: string; years: number | null };
  /** The year the season ends in, and its name, "2026-27". */
  season: number;
  label: string;
  /** Every day from October 1 to September 30. */
  days: ApiSeasonDay[];
  pastSeasons: ApiPastSeason[];
  /** The network's credit; attribution is the licence's statement, or "". */
  source: { name: string; url: string; attribution: string };
}

// "no_station": no station with a recent reading and a normal within 50 miles. "unavailable":
// anything else.
export type SnowSeasonFailure = "no_station" | "unavailable";

export type SnowSeasonResult =
  { ok: true; season: ApiSnowSeason } | { ok: false; failure: SnowSeasonFailure } | RateLimited;

/** Port: where the season comes from. lib/medi-api-client.ts is the adapter. */
export interface SnowSeasonSource {
  getSnowSeason(coordinates: Coordinates): Promise<SnowSeasonResult>;
}

/** US and Canadian points ask alike: the API has SNOTEL's, British Columbia's and Alberta's stations. */
export function asksSnowSeason(state: ForecastState): boolean {
  if (state.status !== "ready") return false;
  return ["US", "CA"].includes(state.forecast.point.countryCode.toUpperCase());
}

/** The season for the typed point, or null when the page has no section for it. */
export async function lookUpSnowSeason(
  state: ForecastState,
  source: SnowSeasonSource,
): Promise<SnowSeasonResult | null> {
  if (!asksSnowSeason(state)) return null;
  const parsed = parseCoordinates(state.input);
  if (!parsed.ok) return null;
  return source.getSnowSeason(parsed.coordinates);
}

// --- Words ---

/** "11.8″", "25.0″": water to a tenth, as the stations report it, or "300 mm". */
function waterText(inches: number, system: UnitSystem): string {
  return length(inches, { system, kind: "water", rounding: "tenths" });
}

/** "Red Mountain Pass SNOTEL", "Floe Lake, a BC snow station". */
export function seasonStationName(station: ApiSeasonStation): string {
  switch (station.network) {
    case "SNOTEL":
      return stationName(station.name);
    case "BC snow station":
      return `${station.name}, a BC snow station`;
    case "AB snow station":
      return `${station.name}, an Alberta snow station`;
  }
}

/** What the normal is made from, in one sentence. */
export function normalText(normal: ApiSnowSeason["normal"]): string {
  if (normal.years !== null) {
    return `Normal is the median of ${normal.years} ${normal.years === 1 ? "year" : "years"} on record.`;
  }
  const span = /^(\d{4})-(\d{4})$/.exec(normal.period);
  return span
    ? `Normal is the ${span[1]} to ${span[2]} median.`
    : `Normal is the median of ${normal.period}.`;
}

/** Overview's link to the section. Null when it is too early to compare. */
export function snowpackLine(season: ApiSnowSeason): string | null {
  const { percentOfNormal } = season.summary;
  return percentOfNormal === null ? null : `Snowpack is ${percentOfNormal}% of normal`;
}

/** "April 25". */
function monthDay(month: number, day: number): string {
  // A leap year, so February 29 stays itself.
  return new Intl.DateTimeFormat("en-US", {
    month: "long",
    day: "numeric",
    timeZone: "UTC",
  }).format(new Date(Date.UTC(2024, month - 1, day)));
}

// --- The chart ---

/** viewBox height; the width is the number of days. The SVG stretches both ways to its box. */
export const SEASON_CHART_HEIGHT = 300;
const DAY_MS = 86_400_000;
/** February 29 counted from October 1; March 1 in a season without one. */
const LEAP_DAY = 31 + 30 + 31 + 31 + 28;

/** One past season to compare, its values lined up with this season's days by calendar date. */
export interface PastSeasonLine {
  season: number;
  /** "2025-26". */
  label: string;
  /** "1982-83, lowest peak on record", for the choice. */
  name: string;
  water: Value[];
  /** Its February 29 is an empty day put in to line it up, not a missing reading. */
  leapDayAdded: boolean;
}

/** Everything the chart needs, small enough to send to the browser once. */
export interface SeasonChart {
  /** What its scale is round in, and its readings are written in. */
  units: UnitSystem;
  /** "2026-27". */
  label: string;
  /** The season's October 1, "2026-10-01"; day i is i days later. */
  start: string;
  water: Value[];
  normal: Value[];
  /** The newest day with a reading; null when the season has none yet. */
  latest: number | null;
  /** That day as a date and in words, "Tue, Dec 29" (MEDI-756). */
  newest: { iso: string; text: string } | null;
  /** The lead's day and percent, so the chart never says another percent for it; null off the chart. */
  summary: { day: number; percent: number | null } | null;
  /** The scale's top, in inches; it starts at 0. */
  top: number;
  /** Gridlines from 0 up: `y` in viewBox units. The top label carries the unit. */
  grid: { y: number; label: string }[];
  /** The 1st of each month: `day` counted from October 1. */
  months: { day: number; text: string }[];
  /** SVG paths; "" when there is nothing to draw. */
  paths: { range: string; middle: string; normal: string; water: string };
  past: PastSeasonLine[];
}

/** A day's y in viewBox units on a chart whose scale runs from 0 to `top` inches. */
export function seasonY(top: number, inches: number): number {
  return linearScale([0, top], [SEASON_CHART_HEIGHT, 0])(inches);
}

function dateOf(start: string, day: number): string {
  return new Date(Date.parse(`${start}T00:00:00Z`) + day * DAY_MS).toISOString().slice(0, 10);
}

/**
 * A line through the values, one x a day, lifted over a day with no reading so it stays a gap. A
 * day alone between two gaps draws as a dash one day wide, or it would not show at all.
 */
function valuesPath(values: Value[], top: number, skip: (day: number) => boolean = () => false) {
  const days = values.map((value, day) => ({ value, day })).filter(({ day }) => !skip(day));
  const points = days.flatMap(({ value, day }, i): Point[] => {
    if (value === null) return [[day, null]];
    const y = seasonY(top, value);
    const alone = (days[i - 1]?.value ?? null) === null && (days[i + 1]?.value ?? null) === null;
    return alone
      ? [
          [day - 0.5, y],
          [day + 0.5, y],
        ]
      : [[day, y]];
  });
  return linePath(points);
}

/**
 * A past season's values against this season's calendar: February 29 is dropped when this season
 * has none, and is an empty day when only this season has one, so March 1 meets March 1.
 */
function alignPast(water: Value[], count: number): Value[] {
  if (water.length === count) return water;
  return water.length < count
    ? [...water.slice(0, LEAP_DAY), null, ...water.slice(LEAP_DAY)]
    : [...water.slice(0, LEAP_DAY), ...water.slice(LEAP_DAY + 1)];
}

function pastName(past: ApiPastSeason): string {
  if (past.highestPeak && past.lowestPeak) return past.label;
  if (past.highestPeak) return `${past.label}, highest peak on record`;
  if (past.lowestPeak) return `${past.label}, lowest peak on record`;
  return past.label;
}

/** The compared season's line. It crosses February 29 when only this season has one. */
export function pastSeasonPath(chart: SeasonChart, past: PastSeasonLine): string {
  return valuesPath(past.water, chart.top, (day) => past.leapDayAdded && day === LEAP_DAY);
}

export function seasonChart(season: ApiSnowSeason, units: UnitSystem = UNIT_SYSTEM): SeasonChart {
  const { days, summary } = season;
  const start = days[0]!.date;
  const water = days.map((d) => d.water);
  const normal = days.map((d) => d.normal);
  // The API keeps the summary for an hour and the history for six, so the summary can be a day
  // ahead. Its day takes the summary's figures, so the chart and the words above it agree.
  const summaryDay = days.findIndex((d) => d.date === summary.date);
  if (summaryDay >= 0) {
    water[summaryDay] = summary.water;
    normal[summaryDay] = summary.normal;
  }
  const latest = water.findLastIndex((v) => v !== null);
  const newest = days[latest]?.date;
  const past = season.pastSeasons.map((p) => ({
    season: p.season,
    label: p.label,
    name: pastName(p),
    water: alignPast(p.water, days.length),
    leapDayAdded: p.water.length < days.length,
  }));
  // The scale holds every season there is to compare, so choosing one never rescales the chart.
  let highest = units === "metric" ? measureFrom("water", 250, units) : 10;
  for (const values of [water, normal, days.map((d) => d.highest), ...past.map((p) => p.water)]) {
    for (const v of values) if (v !== null && v > highest) highest = v;
  }
  const { domain, ticks } = roundDomain("water", 0, highest, 4, units);
  const top = domain[1];
  const xs = days.map((_, i) => i);
  const ys = (key: "lowest" | "p10" | "p90" | "highest") =>
    days.map((d) => {
      const value = d[key];
      return value === null ? null : seasonY(top, value);
    });
  return {
    units,
    label: season.label,
    start,
    water,
    normal,
    latest: latest < 0 ? null : latest,
    newest: newest === undefined ? null : { iso: newest, text: dayText(newest) },
    summary: summaryDay < 0 ? null : { day: summaryDay, percent: summary.percentOfNormal },
    top,
    grid: ticks.map((t, i) => ({
      y: seasonY(top, t),
      label: tickLabel(t, i === ticks.length - 1, { system: units, kind: "water" }),
    })),
    months: days.flatMap((d, day) =>
      d.date.endsWith("-01")
        ? [
            {
              day,
              text: new Intl.DateTimeFormat("en-US", { month: "short", timeZone: "UTC" }).format(
                new Date(`${d.date}T00:00:00Z`),
              ),
            },
          ]
        : [],
    ),
    paths: {
      range: bandPath(xs, ys("lowest"), ys("highest")),
      middle: bandPath(xs, ys("p10"), ys("p90")),
      normal: valuesPath(normal, top),
      water: valuesPath(water, top),
    },
    past,
  };
}

/** What one date reads, in words. */
export interface SeasonReading {
  /** "Tue, Dec 29". */
  date: string;
  /** "11.8″", "No reading", or "Not yet" after the newest reading. */
  water: string;
  /** "9.5″", or "No normal" when too few years have that day. */
  normal: string;
  /** "124%"; null without both values, or when the normal is under 1 inch. */
  percent: string | null;
  /** The compared season's value; null when none is chosen. */
  past: string | null;
}

export function readingOn(
  chart: SeasonChart,
  day: number,
  past: PastSeasonLine | null,
): SeasonReading {
  const water = chart.water[day] ?? null;
  const normal = chart.normal[day] ?? null;
  const compared = past?.water[day] ?? null;
  const percent =
    water === null || normal === null || normal < MIN_NORMAL_INCHES
      ? null
      : day === chart.summary?.day
        ? chart.summary.percent
        : Math.round((water / normal) * 100);
  return {
    date: dayText(dateOf(chart.start, day)),
    water:
      water !== null
        ? waterText(water, chart.units)
        : day > (chart.latest ?? -1)
          ? "Not yet"
          : "No reading",
    normal: normal === null ? "No normal" : waterText(normal, chart.units),
    percent: percent === null ? null : `${percent}%`,
    past:
      past === null ? null : compared === null ? "No reading" : waterText(compared, chart.units),
  };
}

/** The reading as the date slider announces it, with units in words. */
export function spokenReading(reading: SeasonReading, past: PastSeasonLine | null): string {
  const parts = [`This season ${reading.water}`, `normal ${reading.normal}`];
  if (reading.percent) parts.push(`${reading.percent} of normal`);
  if (past && reading.past) parts.push(`${past.label} ${reading.past}`);
  return spokenLengths(`${reading.date}: ${parts.join(", ")}`);
}

// --- The section ---

export interface SeasonSnowpackView {
  /** "124% of normal", or "Too early to compare". */
  lead: string;
  /** "11.8″ of water in the snow on Tue, Dec 29. Normal for the date is 9.5″." */
  water: string;
  /** "47% of the usual peak, 25.0″ around April 25."; null when the station has no usual peak. */
  peak: string | null;
  station: string;
  /** "0.5 miles away at 11,060 ft, 62 ft below this point". */
  where: string;
  url: string;
  /** "Normal is the 1991 to 2020 median." */
  normal: string;
  chart: SeasonChart;
}

/** Everything the section writes and draws, from the API's answer and the point's elevation. */
export function seasonSnowpackView(
  season: ApiSnowSeason,
  pointElevationFeet: number,
  units: UnitSystem = UNIT_SYSTEM,
): SeasonSnowpackView {
  const { station, summary } = season;
  const { usualPeak, percentOfPeak, percentOfNormal } = summary;
  return {
    lead: percentOfNormal === null ? "Too early to compare" : `${percentOfNormal}% of normal`,
    water:
      `${waterText(summary.water, units)} of water in the snow on ${dayText(summary.date)}. ` +
      `Normal for the date is ${waterText(summary.normal, units)}.`,
    peak:
      usualPeak && percentOfPeak !== null
        ? `${percentOfPeak}% of the usual peak, ${waterText(usualPeak.water, units)} around ${monthDay(usualPeak.month, usualPeak.day)}.`
        : null,
    station: seasonStationName(station),
    where: whereText(station, pointElevationFeet, units),
    url: station.url,
    normal: normalText(season.normal),
    chart: seasonChart(season, units),
  };
}
