// Pure rules for the "Hour by hour" section's own choices (MEDI-301): how many days the charts
// show, which chart groups are closed, the night columns and the words in each group's header.
// No React and no browser: the field passes localStorage, and tests pass a fake.

import { lengthRange } from "../../lib/units";
import { dayName, hoursOn } from "./forecast";
import { dayDate, LONGEST, type ModelReading, type Readings } from "./stake";

/** The ranges the reader can choose, in days. */
export const RANGES = [3, 7, 14] as const;
export type RangeDays = (typeof RANGES)[number];

/** The widest screen, in px, that counts as a phone. globals.css uses the same 700 px. */
export const PHONE_MAX_WIDTH = 700;
/** The media query the field listens to, so the range's default and the layout share one width. */
export const PHONE_QUERY = `(max-width: ${PHONE_MAX_WIDTH}px)`;

/** True at 700 px and narrower. */
export function isPhoneWidth(width: number): boolean {
  return width <= PHONE_MAX_WIDTH;
}

/** Above 700 px the charts open on a week; at 700 px and narrower, on 3 days. */
export function defaultRange(phone: boolean): RangeDays {
  return phone ? 3 : 7;
}

/**
 * The chance cells' text. At 14 days a phone's cell is about 23 px wide, too narrow for "100%",
 * so the sign is left off there and the row's note says the numbers are percent.
 */
export function chanceCellText(text: string, short: boolean): string {
  return short ? text.replace("%", "") : text;
}

/** Past this many days the models step every 3 to 6 hours. */
export const COARSE_AFTER_DAYS = 5;
export const COARSE_NOTE =
  "Past about day 5 the models step every 3 to 6 hours, so later days read as blocks, not exact hours.";

/** The part of the browser's storage these choices use, so tests can pass a fake. */
export type ChoiceStore = Pick<Storage, "getItem" | "setItem">;

/** The localStorage keys. */
export const RANGE_KEY = "medi.hourlyDays";
export const CLOSED_KEY = "medi.closedCharts";
/** The groups closed at first that the reader has opened (MEDI-303). */
export const OPENED_KEY = "medi.openedCharts";

/** A stored range, or null when it is missing or not one of the three. */
export function parseRange(stored: string | null): RangeDays | null {
  const n = Number(stored);
  return (RANGES as readonly number[]).includes(n) ? (n as RangeDays) : null;
}

/** The reader's saved range, or null when the device holds none or storage throws. */
export function readRange(store: ChoiceStore | null): RangeDays | null {
  try {
    return parseRange(store?.getItem(RANGE_KEY) ?? null);
  } catch {
    return null;
  }
}

/** Keeps the range; when storage is missing or throws, it lasts until the page closes. */
export function writeRange(store: ChoiceStore | null, days: RangeDays): void {
  try {
    store?.setItem(RANGE_KEY, String(days));
  } catch {
    // Nothing to do: the choice stays as made on this page.
  }
}

/** The chart groups that open and close, in page order (MEDI-303). */
export const CHART_IDS = [
  "snow",
  "snowfall",
  "temperature",
  "freezing",
  "wind",
  "sky",
  "depth",
] as const;
export type ChartId = (typeof CHART_IDS)[number];

/** The groups closed until the reader opens them: snow depth (MEDI-303). */
export const DEFAULT_CLOSED: readonly ChartId[] = ["depth"];

/** A stored list of ids, or [] when it is missing or not a list. */
/** The ids stored under `key`; none when nothing is stored, it doesn't parse or storage throws. */
function storedIds(store: ChoiceStore | null, key: string): unknown[] {
  try {
    const stored = store?.getItem(key) ?? null;
    if (stored === null) return [];
    const value: unknown = JSON.parse(stored);
    return Array.isArray(value) ? value : [];
  } catch {
    return [];
  }
}

/**
 * The closed groups, known ids only: the ones the reader closed, plus each group closed at first
 * that the reader hasn't opened. Closed and opened ones are kept apart, so a chart added later
 * starts as its default says. A key with nothing stored, a value that doesn't parse, or storage
 * that throws counts as an empty list, so with neither key only the groups closed at first are closed.
 */
export function readClosed(store: ChoiceStore | null): ChartId[] {
  // Each key is read on its own, so a bad value under one never discards the other.
  const closed = storedIds(store, CLOSED_KEY);
  const opened = storedIds(store, OPENED_KEY);
  return CHART_IDS.filter(
    (id) => closed.includes(id) || (DEFAULT_CLOSED.includes(id) && !opened.includes(id)),
  );
}

/** Opens a closed group or closes an open one, and keeps the result on the device. */
export function toggleClosed(
  closed: readonly ChartId[],
  id: ChartId,
  store: ChoiceStore | null,
): ChartId[] {
  const next = closed.includes(id) ? closed.filter((c) => c !== id) : [...closed, id];
  try {
    store?.setItem(CLOSED_KEY, JSON.stringify(next));
    store?.setItem(OPENED_KEY, JSON.stringify(DEFAULT_CLOSED.filter((c) => !next.includes(c))));
  } catch {
    // Nothing to do: the groups stay as set on this page.
  }
  return next;
}

/** Set once the likely range's "How to read this" has been on the screen (MEDI-654). */
export const EXPLAINED_KEY = "medi.rangeExplained";

/**
 * Whether this device has shown the likely range's "How to read this" before: it then starts closed.
 * False when storage is missing or throws, so it starts open.
 */
export function wasExplained(store: ChoiceStore | null): boolean {
  try {
    return (store?.getItem(EXPLAINED_KEY) ?? null) !== null;
  } catch {
    return false;
  }
}

/** Keeps that it has been shown; when storage is missing or throws, the next visit shows it open. */
export function keepExplained(store: ChoiceStore | null): void {
  try {
    store?.setItem(EXPLAINED_KEY, "1");
  } catch {
    // Nothing to do: it opens and closes all the same.
  }
}

/** How many of the first hours the range covers: the hours on its first `days` dates. */
export function rangeHours(times: string[], dates: string[], days: RangeDays): number {
  return hoursOn(times, dates.slice(0, days));
}

/**
 * The range that shows `date`: the current one when the date is already in it, else the smallest
 * wider one that holds it. Null when no range does, such as a date past the hours sent. A pressed
 * day card uses it, so a card past the chosen range widens the charts instead of doing nothing.
 */
export function rangeShowing(dates: string[], current: RangeDays, date: string): RangeDays | null {
  const at = dates.indexOf(date);
  if (at < 0) return null;
  return RANGES.find((days) => days >= current && at < days) ?? null;
}

/**
 * The range the charts open with: the reader's saved one, widened when the day they chose in another
 * view is past it (MEDI-706). Null leaves it to the screen's width, whose smallest range shows the
 * day already.
 */
export function firstRange(
  saved: RangeDays | null,
  dates: string[],
  day: string | null,
): RangeDays | null {
  const showing = day === null ? null : rangeShowing(dates, saved ?? RANGES[0], day);
  return showing === null || showing === RANGES[0] ? saved : showing;
}

/** The stake's hour kept inside a range of `hours`: past its end, the range's last hour. */
export function clampHour(hour: number, hours: number): number {
  return Math.max(0, Math.min(hour, hours - 1));
}

const HOUR_MS = 60 * 60 * 1000;

/**
 * The night columns, as [from, to] in hours from the first hour's start, from each date's sunset
 * to the next date's sunrise. Before the first sunrise is night too, and after the last sunset
 * runs to the end. A missing sunrise or sunset leaves that night out, rather than guess it. Read
 * from each time's own offset, so a time zone change is placed right.
 */
export function nightSpans(
  times: string[],
  sunrise: readonly (string | null)[] = [],
  sunset: readonly (string | null)[] = [],
): [number, number][] {
  const first = Date.parse(times[0] ?? "");
  if (Number.isNaN(first)) return [];
  const end = times.length;
  const at = (iso: string | null | undefined) => {
    const t = iso ? Date.parse(iso) : NaN;
    return Number.isNaN(t) ? null : (t - first) / HOUR_MS;
  };
  const spans: [number, number][] = [];
  const add = (from: number | null, to: number | null) => {
    if (from === null || to === null) return;
    const a = Math.max(0, from);
    const b = Math.min(end, to);
    if (b > a) spans.push([a, b]);
  };
  if (sunrise.length > 0) add(0, at(sunrise[0]));
  sunset.forEach((set, d) => {
    add(at(set), d + 1 < sunrise.length ? at(sunrise[d + 1]) : end);
  });
  return spans;
}

/** The night columns inside the first `hours` hours. */
export function nightsWithin(spans: [number, number][], hours: number): [number, number][] {
  return spans.flatMap(([a, b]) =>
    a < hours ? [[a, Math.min(b, hours)] as [number, number]] : [],
  );
}

/**
 * A day band cell's words. At 14 days a cell is about 23 px wide at 360 px, so the weekday drops
 * to two letters and the month goes: "Tu 29". Otherwise "Tue", "Dec 29".
 */
export function dayBandWords(date: string, short: boolean): [string, string] {
  if (short) return [dayName(date).slice(0, 2), String(Number(date.slice(8, 10)))];
  const [weekday = "", month = "", day = ""] = dayDate(date).split(" ");
  return [weekday, `${month} ${day}`];
}

/** A group header: the chart's reading at the stake (null for a dash) and a short note. */
export interface GroupHeader {
  reading: string | null;
  note: string;
}

function depthRange(models: ModelReading[]): string | null {
  const values = models.flatMap((m) => (m.value === null ? [] : [m.value]));
  if (values.length === 0) return null;
  return lengthRange(Math.min(...values), Math.max(...values), { rounding: "whole" });
}

const PAST_FREEZING = "Past these models' range";
const RAIN_NOTE = "Above the dashed line, rain can reach this point";
const MODEL_RANGE = "Lowest to highest model";
const NO_DIRECTION = "Direction not given";

/**
 * The longest reading and note each header can show as the stake moves, so it keeps one height
 * (MEDI-620; LONGEST in stake.ts). No notes: the header's note is the same at every hour.
 */
export const LONGEST_HEADERS: Record<
  ChartId,
  { reading: readonly string[]; note: readonly string[] }
> = {
  snow: { reading: [LONGEST.snowSpan], note: [] },
  snowfall: { reading: [LONGEST.blockSpan], note: [] },
  temperature: { reading: [`${LONGEST.temperatureSpan}°F`], note: [] },
  freezing: { reading: [`${LONGEST.freezingSpan} ft`], note: [RAIN_NOTE, PAST_FREEZING] },
  wind: {
    reading: LONGEST.gusts.map((gusts) => `${LONGEST.wind} mph, ${gusts}`),
    note: [...LONGEST.directions.map((d) => `From the ${d}`), NO_DIRECTION],
  },
  sky: { reading: [LONGEST.sky], note: [] },
  depth: { reading: [LONGEST.depthSpan], note: [] },
};

/** What each group's header says at the stake, so a closed chart still gives its reading. */
export function groupHeaders(read: Readings): Record<ChartId, GroupHeader> {
  const { wind, freezing } = read;
  return {
    snow: { reading: read.snow.range, note: MODEL_RANGE },
    snowfall: { reading: read.snowfall.range, note: "Lowest to highest model, per 6 hours" },
    temperature: {
      reading: read.temperature.range === null ? null : `${read.temperature.range}°F`,
      note: MODEL_RANGE,
    },
    freezing: {
      reading: freezing.range === null ? null : `${freezing.range} ft`,
      note: !freezing.sent
        ? "No model sends it here"
        : freezing.range === null
          ? PAST_FREEZING
          : RAIN_NOTE,
    },
    wind: {
      reading: wind.speed === null ? null : `${wind.speed} mph, ${wind.gust}`,
      note: wind.direction ? `From the ${wind.direction}` : NO_DIRECTION,
    },
    sky: { reading: read.sky.word, note: "Cloud at three levels" },
    depth: { reading: read.depth ? depthRange(read.depth.models) : null, note: "Model estimates" },
  };
}
