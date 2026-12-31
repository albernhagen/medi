// Pure rules for the snow field and its snow stake (MEDI-80, design.md: The snow field). No React,
// so the hour picking, the x scale, the slider alignment and the readings are unit tested here.
// Values are rounded once, here at display, never before.

import { compassWord, niceDomain } from "./chart-geometry";
import { stakeMathText } from "./snow-math";
import { length, lengthRange } from "../../lib/units";
import {
  dayName,
  isNoSnow,
  mean,
  spread,
  type HourlyForecast,
  type ModelKey,
  type ModelSeries,
  type SnowDay,
  type Value,
} from "./forecast";
import {
  blockAt,
  feelsLikeText,
  feetText,
  freezingModels,
  gustModels,
  skyDetails,
  skyReading,
  snowBlocks,
  snowBlockWords,
  type SkyReading,
  type SnowBlockWords,
} from "./hourly-charts";

/**
 * The hour the stake starts at: the last hour of the day with the most snow (the largest middle
 * across models). Hour 0 when no day has snow.
 */
export function startHour(times: string[], days: SnowDay[]): number {
  const withSnow = days.filter((d) => !isNoSnow(d.snow));
  if (withSnow.length === 0) return 0;
  const best = withSnow.reduce((a, b) => (b.snow!.middle > a.snow!.middle ? b : a));
  const last = times.findLastIndex((t) => t.startsWith(best.date));
  return Math.max(0, last);
}

/**
 * Where the stake goes when the page's data is loaded again (MEDI-647): the hours may start on
 * another day, so it stays on `time`, its date and hour, while the new hours have it. Else `start`,
 * the hour a new page opens on.
 */
export function hourAfterReload(time: string | undefined, times: string[], start: number): number {
  const same = time === undefined ? -1 : times.indexOf(time);
  return same === -1 ? start : same;
}

/** The hour a day card moves the stake to: 3 PM local (MEDI-298). */
export const CARD_HOUR = 15;

/**
 * The hour a day card moves the stake to: 3 PM on that date, else the date's hour nearest to it.
 * Null when the charts' hours don't include the date: the stake stays where it is.
 */
export function stakeHourOn(times: string[], date: string): number | null {
  let best: number | null = null;
  for (const [i, t] of times.entries()) {
    if (!t.startsWith(`${date}T`)) continue;
    const off = Math.abs(Number(t.slice(11, 13)) - CARD_HOUR);
    if (best === null || off < Math.abs(Number(times[best]!.slice(11, 13)) - CARD_HOUR)) best = i;
  }
  return best;
}

const MONTHS = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
];

const monthOf = (date: string) => MONTHS[Number(date.slice(5, 7)) - 1] ?? "";

/** "2026-12-30" reads "Wed Dec 30": the day band's cell and the start of the stake reading. */
export function dayDate(date: string): string {
  return `${dayName(date).slice(0, 3)} ${monthOf(date).slice(0, 3)} ${Number(date.slice(8, 10))}`;
}

/** 23 reads "11 PM", 0 reads "12 AM": an hour of the day on a 12-hour clock. */
export const clockWords = (hour: number) =>
  `${hour % 12 === 0 ? 12 : hour % 12} ${hour < 12 ? "AM" : "PM"}`;

const clockHour = (time: string) => clockWords(Number(time.slice(11, 13)));

/** "2026-12-30T23:00" reads "Wed Dec 30, 11 PM". */
export function hourLabel(time: string): string {
  return `${dayDate(time.slice(0, 10))}, ${clockHour(time)}`;
}

/**
 * The same label in two parts, "Wed" and "Dec 30, 11 PM", so the pinned stake row can drop the
 * weekday where its column is narrow and keep the date and hour (MEDI-423).
 */
export function hourLabelParts(time: string): { weekday: string; dateTime: string } {
  const label = hourLabel(time);
  const space = label.indexOf(" ");
  if (space < 0) return { weekday: "", dateTime: label };
  return { weekday: label.slice(0, space), dateTime: label.slice(space + 1) };
}

/** The same hour in whole words for screen readers: "Wednesday, December 30, 11 PM". */
export function hourWords(time: string): string {
  const date = time.slice(0, 10);
  return `${dayName(date)}, ${monthOf(date)} ${Number(date.slice(8, 10))}, ${clockHour(time)}`;
}

/** One cell per local date, in order: the first hour it starts at and how many hours it has. */
export function dayCells(times: string[]): { date: string; first: number; count: number }[] {
  const cells: { date: string; first: number; count: number }[] = [];
  times.forEach((time, i) => {
    const date = time.slice(0, 10);
    const last = cells.at(-1);
    if (last?.date === date) last.count += 1;
    else cells.push({ date, first: i, count: 1 });
  });
  return cells;
}

/** The hours that start at local midnight, past the first hour (the chart's left edge). */
export function midnightHours(times: string[]): number[] {
  return times.flatMap((time, i) => (i > 0 && time.slice(11, 13) === "00" ? [i] : []));
}

const HOUR_MS = 60 * 60 * 1000;

/**
 * The hour `now` (milliseconds since 1970) falls in, read from each time's own offset, such as
 * "2026-12-30T23:00:00-07:00". Null when now is outside the forecast or a time has no date.
 */
export function nowHour(times: string[], now: number): number | null {
  const i = times.findIndex((time) => {
    const start = Date.parse(time);
    return start <= now && now < start + HOUR_MS;
  });
  return i < 0 ? null : i;
}

/** The one x scale every row shares: hour divided by the number of hours, times the width. */
export function xAt(hour: number, width: number, hours: number): number {
  return hours > 0 ? (hour / hours) * width : 0;
}

/** The hour nearest to `x` pixels from the left of a chart, kept inside the forecast. */
export function hourAt(x: number, width: number, hours: number): number {
  if (!(width > 0) || hours <= 0) return 0;
  return Math.min(hours - 1, Math.max(0, Math.round((x / width) * hours)));
}

/**
 * Where to put a range input so its thumb centre sits on the stake at every hour. A thumb travels
 * inside the track, so its centre runs from thumb/2 to width - thumb/2. Shifting the input left by
 * half a thumb and widening it by one thumb lines the centre up with `xAt` from the first hour to
 * the last.
 */
export function sliderBox(
  width: number,
  hours: number,
  thumb: number,
): { left: number; width: number } {
  const span = hours > 1 ? (width * (hours - 1)) / hours : 0;
  return { left: -thumb / 2, width: thumb + span };
}

/** The thumb centre for `hour`, in chart pixels, as a browser draws it in `sliderBox`. */
export function thumbCentre(hour: number, width: number, hours: number, thumb: number): number {
  const box = sliderBox(width, hours, thumb);
  const fraction = hours > 1 ? hour / (hours - 1) : 0;
  return box.left + thumb / 2 + fraction * (box.width - thumb);
}

export interface ModelReading {
  /** The API's model id. */
  id: string;
  key: ModelKey;
  name: string;
  value: Value;
  /** Rounded text, or null for a dash: the model has no value at this hour. */
  text: string | null;
}

export interface Readings {
  label: string;
  snow: { models: ModelReading[]; range: string | null; middle: string | null };
  /** The hour's water times its snow ratio, or that part of it is rain; null when dry or missing. */
  snowMath: string | null;
  /**
   * The stake's 6-hour block on the snowfall chart (MEDI-303): its range, water and rain, and each
   * model's snow over it, only the models with a value at every hour of the block.
   */
  snowfall: SnowBlockWords & { models: ModelReading[] };
  /** feelsLike: "feels like 16°", the point's own, or null when it has no value. */
  temperature: { models: ModelReading[]; range: string | null; feelsLike: string | null };
  /**
   * Freezing level (MEDI-303): each model that sends it, null at an hour it has no value for
   * (MEDI-620), and their range in feet. `sent` is whether any model sends it at all; with no range
   * at the hour, past their range.
   */
  freezing: { models: ModelReading[]; range: string | null; sent: boolean };
  /**
   * Each model's snow depth in whole inches, only the models with depth at some hour. Null when no
   * model has depth: the field leaves the row out.
   */
  depth: { models: ModelReading[] } | null;
  /**
   * speed: the models' middle wind. gust: "gusts 21–30", the lowest to highest model at the hour,
   * or "gusts not given". gusts: each model that sends gusts (MEDI-303), null at an hour it has
   * none (MEDI-620).
   */
  wind: { speed: string | null; direction: string | null; gust: string; gusts: ModelReading[] };
  /** The sky chart's word and its text line at the hour (MEDI-303). */
  sky: SkyReading;
}

export function degrees(value: number): string {
  return String(Math.round(value));
}

const WATER = { kind: "water", rounding: "hundredths" } as const;

/** Snow at the stake: one decimal with its mark, "3.1″". */
const snowText = (v: number) => length(v, { rounding: "tenths" });
/** Depth in whole inches with its mark, "44″". */
const depthText = (v: number) => length(v, { rounding: "whole" });

/**
 * The models with snow depth at some hour, in the API's order. A model that sends no depth at all
 * (NBM and AIFS today) gets no line and no reading on the snow depth row.
 */
export function depthModels(hourly: HourlyForecast): ModelSeries[] {
  return hourly.models.filter((m) => m.hours.some((h) => h.snowDepth !== null));
}

const reading = (m: ModelSeries, value: Value, text: (v: number) => string): ModelReading => ({
  id: m.id,
  key: m.key,
  name: m.name,
  value,
  text: value === null ? null : text(value),
});

/**
 * Everything the reading columns show for one hour, for the models in `hourly`: pass it through
 * showOnly first and the readings list only the lines that are on. The snowfall reading is empty
 * from hour `until`, the first hour of day 8 when the range shows it (MEDI-342).
 */
export function readingsAt(
  hourly: HourlyForecast,
  hour: number,
  until: number = hourly.times.length,
): Readings {
  const named = hourly.models;
  const snowSpread = hourly.snowTotal[hour] ?? null;
  const tempSpread = hourly.temperature[hour] ?? null;
  const withDepth = depthModels(hourly);
  const wind = hourly.wind[hour] ?? null;
  const direction = hourly.direction[hour] ?? null;
  const block = blockAt(snowBlocks(hourly, until), hour);
  const freezing = freezingModels(hourly).map((m) =>
    reading(m, m.hours[hour]?.freezingLevel ?? null, feetText),
  );
  const gusts = gustModels(hourly).map((m) => reading(m, m.hours[hour]?.gust ?? null, degrees));
  const span = (models: ModelReading[], text: (v: number) => string) => {
    const values = models.flatMap((m) => (m.value === null ? [] : [m.value]));
    if (values.length === 0) return null;
    const [low, high] = [text(Math.min(...values)), text(Math.max(...values))];
    return low === high ? low : `${low}–${high}`;
  };
  const gustSpan = span(gusts, degrees);
  return {
    label: hourLabel(hourly.times[hour] ?? ""),
    snow: {
      models: named.map((m) => reading(m, m.snowTotal[hour] ?? null, snowText)),
      range: snowSpread
        ? lengthRange(snowSpread.low, snowSpread.high, { rounding: "tenths" })
        : null,
      middle: snowSpread ? snowText(snowSpread.middle) : null,
    },
    snowMath: stakeMathText(
      hourly.water[hour] ?? null,
      hourly.snowWater[hour] ?? null,
      hourly.rainWater[hour] ?? null,
      hourly.snowRatio[hour] ?? null,
    ),
    snowfall: {
      ...snowBlockWords(block),
      models: (block?.models ?? []).map(({ model, snow }) => reading(model, snow, snowText)),
    },
    temperature: {
      models: named.map((m) => reading(m, m.hours[hour]?.temperature ?? null, degrees)),
      range: tempSpread ? `${degrees(tempSpread.low)}–${degrees(tempSpread.high)}` : null,
      feelsLike: feelsLikeText(hourly.feelsLike[hour] ?? null),
    },
    freezing: {
      models: freezing,
      range: span(freezing, (v) => feetText(v).replace(/ ft$/, "")),
      sent: freezing.length > 0,
    },
    depth:
      withDepth.length === 0
        ? null
        : {
            models: withDepth.map((m) => reading(m, m.hours[hour]?.snowDepth ?? null, depthText)),
          },
    wind: {
      speed: wind === null ? null : degrees(wind),
      direction: direction === null ? null : compassWord(direction),
      gust: gustSpan === null ? "gusts not given" : `gusts ${gustSpan}`,
      gusts,
    },
    sky: skyReading(hourly, hour),
  };
}

const TENTHS = { rounding: "tenths" } as const;
const longestBlock = snowBlockWords({
  from: 0,
  to: 6,
  models: [],
  low: 18.8,
  high: 28.8,
  water: 8.88,
  ratio: 88,
  rain: 8.88,
});
const longestSky = { word: null, precipChance: "100%", humidity: "100%" };

/**
 * The longest text each readout can show at any hour (MEDI-620), written by the same functions as
 * the readouts, so a reworded one keeps its room. The page lays them out unseen under the text
 * shown, so a block is always as tall as its longest text and nothing under it moves with the
 * stake. A list has one entry per wording. Digits all have one width, so any will do; the numbers
 * are longer than any forecast's. long-range-page.test.tsx checks every hour's text against them.
 */
export const LONGEST = {
  /** A snow total over the days shown, and the lowest to highest one. */
  snow: length(288.8, TENTHS),
  snowSpan: lengthRange(188.8, 288.8, TENTHS),
  snowMath: [
    stakeMathText(0.88, 0.88, 0, 28.8)!,
    // All the water, with the longer of its two endings: "part rain" and "all rain".
    stakeMathText(0.88, 0.8, 0.08, null)!,
  ],
  blockSpan: longestBlock.range!,
  blockWater: longestBlock.water!,
  blockRain: longestBlock.rain!,
  depthSpan: lengthRange(188, 288, { rounding: "whole" }),
  temperatureSpan: "-88–-88",
  feelsLike: feelsLikeText(-88)!,
  freezingSpan: "18,800–28,800",
  wind: "188",
  gustSpan: "188 to 288",
  gusts: ["gusts 188–288", "gusts not given"],
  directions: [compassWord(225), compassWord(315)],
  sky: "Mostly cloudy",
  skyDetails: ["10 mi or more", "0.8 mi"].map((visibility) =>
    skyDetails({ ...longestSky, visibility })!,
  ),
} as const;

/** Readings highest first, the order their dots sit on the stake. Models with no value go last. */
export function dotOrder(models: ModelReading[]): ModelReading[] {
  return [...models].sort((a, b) => (b.value ?? -Infinity) - (a.value ?? -Infinity) || 0);
}

/** Space between the stake and its card, and the widest a card gets, in px. */
export const CARD_GAP = 14;
export const CARD_WIDTH = 190;

/** Where the card goes: right of the stake, or left of it when the right side has no room. */
export function cardBox(x: number, width: number): { left: number } | { right: number } {
  return x + CARD_GAP + CARD_WIDTH <= width
    ? { left: x + CARD_GAP }
    : { right: width - x + CARD_GAP };
}

/** A day's snow from the lowest to the highest model, such as "0.7–7.9″". */
export function dayRangeText(day: SnowDay): string {
  if (day.snow === null) return "No data";
  if (isNoSnow(day.snow)) return "No snow";
  return lengthRange(day.snow.low, day.snow.high, { rounding: "tenths" });
}

export interface TableRow {
  key: ModelKey | "average";
  name: string;
  /** One cell per day: rounded inches with the mark, "3.1″", or null for a dash. */
  cells: (string | null)[];
  /** The same day's water to two decimals with the mark, rain included, or null for a dash. */
  water: (string | null)[];
}

const water2 = (value: Value) => (value === null ? null : length(value, WATER));

/**
 * The snow by model table: every model by day, each total rounded once, with its water over the same
 * hours. A last row gives the average of the models in consensus that have a snow total that day, and
 * the average water of those same models, so the row's two numbers describe one set of models.
 */
export function snowTable(days: SnowDay[]): TableRow[] {
  const first = days[0]?.byModel ?? [];
  const rows: TableRow[] = first.map(({ model }) => {
    const of = (d: SnowDay) => d.byModel.find((b) => b.model.id === model.id);
    return {
      key: model.key,
      name: model.name,
      cells: days.map((d) => {
        const total = of(d)?.total ?? null;
        return total === null ? null : snowText(total);
      }),
      water: days.map((d) => water2(of(d)?.water ?? null)),
    };
  });
  if (rows.length === 0) return rows;
  rows.push({
    key: "average",
    name: "Average",
    cells: days.map((d) => (d.snow === null ? null : snowText(d.snow.middle))),
    water: days.map((d) =>
      water2(
        spread(
          d.byModel.filter((b) => b.model.inConsensus && b.total !== null).map((b) => b.water),
          mean,
        )?.middle ?? null,
      ),
    ),
  });
  return rows;
}

/** Whether a finger has moved far enough, and more across than down, to be moving the stake. */
export function isSideways(dx: number, dy: number): boolean {
  return Math.abs(dx) >= 6 && Math.abs(dx) > Math.abs(dy);
}

/** Labelled snow gridlines above 0: every 5 in, or wider steps for a bigger storm. */
export function snowTicks(top: number): number[] {
  const step = top < 20 ? 5 : top < 50 ? 10 : 20;
  return Array.from({ length: Math.floor(top / step) }, (_, k) => (k + 1) * step);
}

/** Top of the snow scale: 10 in, or more for a bigger storm, in whole inches. */
export function snowTop(highs: number[]): number {
  const high = Math.max(0, ...highs);
  return high <= 10 ? 10 : Math.ceil(high / 2) * 2;
}

/**
 * The snow depth row's scale: from 0 to a round number at or above the deepest model, at least
 * 10 in, so a thin pack doesn't fill the row. Steps of 5, 10, 20, 50 or 100 in up to 200 in and past.
 */
export function depthDomain(highs: number[]): { domain: [number, number]; ticks: number[] } {
  return niceDomain(0, Math.max(10, ...highs), 3);
}

/** Half the stake's footprint: the pole is 8 px wide and the dots 12 px, so 7 px clears both. */
const STAKE_CLEARANCE = 7;
/**
 * Label widths in px, each a little over the text measured in Chromium at the charts' 14 px label
 * size (2026-12-29): the widest scale labels are "60 mph" at 47.7 and "100 mph" at 56.5; "Freezing,
 * 32°F" is 87.5; the snow total's long note is 209.2 and its short one 124.2. stake.test.ts pins
 * the note texts to their widths, so a reworded note fails until its width is measured again.
 */
export const SCALE_LABEL_WIDTH = 58;
export const FREEZING_LABEL_WIDTH = 100;
/** The snow total's notes, longest first: the first with room is drawn (the long one never on phones). */
export const SOLID_NOTES = [
  { text: "Every model has at least this much", width: 215 },
  { text: "Every model has this", width: 128 },
] as const;
/** How far a left-edge label sits from the chart's left edge. Drawing and placing share it. */
export const LABEL_INSET = 4;
/**
 * Where the freezing label starts when it moves to the left edge: past the temperature scale's own
 * label, which always sits there, so the two never share a spot.
 */
export const FREEZING_LEFT_X = LABEL_INSET + SCALE_LABEL_WIDTH + 8;

/** The spans, in px from the chart's left, that the stake and its readout box cover. */
export function coveredSpans(stakeX: number, width: number, card: boolean): [number, number][] {
  const spans: [number, number][] = [[stakeX - STAKE_CLEARANCE, stakeX + STAKE_CLEARANCE]];
  if (card) {
    const box = cardBox(stakeX, width);
    const left = "left" in box ? box.left : width - box.right - CARD_WIDTH;
    spans.push([left, left + CARD_WIDTH]);
  }
  return spans;
}

/**
 * The span a label of `labelWidth` px takes on an edge. `leftX` is where it starts on the left
 * edge, for a label drawn further in than LABEL_INSET.
 */
export function labelSpan(
  side: "left" | "right",
  width: number,
  labelWidth: number,
  leftX = LABEL_INSET,
): [number, number] {
  const from = side === "left" ? leftX : width - LABEL_INSET - labelWidth;
  return [from, from + labelWidth];
}

/**
 * Which edge a label of `labelWidth` px sits on, so neither the stake nor its card covers it. The
 * `preferred` edge wins when it is clear; otherwise the other one; if neither is, the preferred.
 * `card` says whether the readout box is drawn (phones show the readings above the charts).
 * `leftX` is where the label is drawn on the left edge, so the span checked is the span drawn.
 */
export function labelSide(
  stakeX: number,
  width: number,
  labelWidth: number,
  preferred: "left" | "right",
  card: boolean,
  leftX = LABEL_INSET,
): "left" | "right" {
  const blocked = coveredSpans(stakeX, width, card);
  const clear = (side: "left" | "right") => {
    const [from, to] = labelSpan(side, width, labelWidth, leftX);
    return blocked.every(([a, b]) => to <= a || from >= b);
  };
  const other = preferred === "left" ? "right" : "left";
  return clear(preferred) || !clear(other) ? preferred : other;
}

/**
 * The right edge for the snow total's note, "Every model has at least this much": the rightmost
 * spot where the solid shading under every model is `minHeight` px tall across the whole text, and
 * the stake stays off it. `heights` is that shading's height at each `xs`. Null: no room for it.
 */
export function solidLabelRight(
  xs: number[],
  heights: (number | null)[],
  textWidth: number,
  minHeight: number,
  stakeX: number,
): number | null {
  for (let i = xs.length - 1; i >= 0; i -= 1) {
    const right = xs[i]! - 10;
    const left = right - textWidth;
    if (left < 0) break;
    if (stakeX + STAKE_CLEARANCE > left && stakeX - STAKE_CLEARANCE < right) continue;
    const inside = xs.flatMap((x, j) => (x >= left && x <= right ? [heights[j] ?? 0] : []));
    if (inside.length > 0 && inside.every((h) => h >= minHeight)) return right;
  }
  return null;
}
