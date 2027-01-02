// Pure rules for the snow field and its snow stake (MEDI-80, design.md: The snow field). No React,
// so the hour picking, the x scale, the slider alignment and the readings are unit tested here.
// Values are rounded once, here at display, never before.

import { compassWord, roundDomain } from "./chart-geometry";
import { stakeMathText } from "./snow-math";
import {
  length,
  lengthRange,
  measureFrom,
  measureIn,
  temperatureRange,
  UNIT_SYSTEM,
  type UnitSystem,
} from "../../lib/units";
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
  freezingModels,
  gustModels,
  levelText,
  skyDetails,
  skyReading,
  snowBlocks,
  snowBlockWords,
  type SkyReading,
  type SnowBlockWords,
} from "./hourly-charts";
import type { ChartId } from "./hour-by-hour";
import { byName, NAME_ROOM } from "./model-lines";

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
  /** Without the unit. feelsLike: "feels like 16°", the point's own, or null when it has no value. */
  temperature: { models: ModelReading[]; range: string | null; feelsLike: string | null };
  /**
   * Freezing level (MEDI-303): each model that sends it, null at an hour it has no value for
   * (MEDI-620), and their range, without its unit. `sent` is whether any model sends it at all; with no range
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

/** A temperature or wind as a whole number in the reader's unit; "+ 0" drops the minus of -0. */
const wholeIn = (kind: "temperature" | "speed", units: UnitSystem) => (value: number) =>
  String(Math.round(measureIn(kind, value, units)) + 0);

/** Snow at the stake: one decimal with its mark, "3.1″". */
const snowIn = (system: UnitSystem) => (v: number) => length(v, { system, rounding: "tenths" });
/** Depth in whole inches with its mark, "44″". */
const depthIn = (system: UnitSystem) => (v: number) => length(v, { system, rounding: "whole" });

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
 * Everything the reading columns and stake cards show for one hour, for the models in `hourly`: pass
 * it through showOnly first and they list only the lines that are on. Every list of models is in
 * `byName` order, whatever the values.
 */
export function readingsAt(
  hourly: HourlyForecast,
  hour: number,
  units: UnitSystem = UNIT_SYSTEM,
): Readings {
  const snowText = snowIn(units);
  const depthText = depthIn(units);
  const degrees = wholeIn("temperature", units);
  const speedText = wholeIn("speed", units);
  const named = byName(hourly.models);
  const snowSpread = hourly.snowTotal[hour] ?? null;
  const tempSpread = hourly.temperature[hour] ?? null;
  const withDepth = byName(depthModels(hourly));
  const wind = hourly.wind[hour] ?? null;
  const direction = hourly.direction[hour] ?? null;
  const block = blockAt(snowBlocks(hourly), hour);
  const freezing = byName(freezingModels(hourly)).map((m) =>
    reading(m, m.hours[hour]?.freezingLevel ?? null, (v) => levelText(v, units)),
  );
  const gusts = byName(gustModels(hourly)).map((m) =>
    reading(m, m.hours[hour]?.gust ?? null, speedText),
  );
  const span = (models: ModelReading[], text: (v: number) => string) => {
    const values = models.flatMap((m) => (m.value === null ? [] : [m.value]));
    if (values.length === 0) return null;
    const [low, high] = [text(Math.min(...values)), text(Math.max(...values))];
    return low === high ? low : `${low}–${high}`;
  };
  const gustSpan = span(gusts, speedText);
  return {
    label: hourLabel(hourly.times[hour] ?? ""),
    snow: {
      models: named.map((m) => reading(m, m.snowTotal[hour] ?? null, snowText)),
      range: snowSpread
        ? lengthRange(snowSpread.low, snowSpread.high, { system: units, rounding: "tenths" })
        : null,
      middle: snowSpread ? snowText(snowSpread.middle) : null,
    },
    snowMath: stakeMathText(
      hourly.water[hour] ?? null,
      hourly.snowWater[hour] ?? null,
      hourly.rainWater[hour] ?? null,
      hourly.snowRatio[hour] ?? null,
      units,
    ),
    snowfall: {
      ...snowBlockWords(block, units),
      models: byName(
        (block?.models ?? []).map(({ model, snow }) => reading(model, snow, snowText)),
      ),
    },
    temperature: {
      models: named.map((m) => reading(m, m.hours[hour]?.temperature ?? null, degrees)),
      range: tempSpread ? spreadText(tempSpread.low, tempSpread.high, units) : null,
      feelsLike: feelsLikeText(hourly.feelsLike[hour] ?? null, units),
    },
    freezing: {
      models: freezing,
      range: span(freezing, (v) => levelText(v, units).replace(/ \w+$/, "")),
      sent: freezing.length > 0,
    },
    depth:
      withDepth.length === 0
        ? null
        : {
            models: withDepth.map((m) => reading(m, m.hours[hour]?.snowDepth ?? null, depthText)),
          },
    wind: {
      speed: wind === null ? null : speedText(wind),
      direction: direction === null ? null : compassWord(direction),
      gust: gustSpan === null ? "gusts not given" : `gusts ${gustSpan}`,
      gusts,
    },
    sky: skyReading(hourly, hour, units),
  };
}

/**
 * The models' temperatures without the letter: "9–21", as it always was in °F. Below zero, where most
 * of a winter is in °C, a dash would read as another minus sign: "-12 to -6".
 */
function spreadText(low: number, high: number, units: UnitSystem): string {
  if (units === "metric") return temperatureRange(low, high, units).replace("°", "");
  const degrees = wholeIn("temperature", units);
  return `${degrees(low)}–${degrees(high)}`;
}

const longestSky = { word: null, precipChance: "100%", humidity: "100%" };

function longestIn(units: UnitSystem) {
  const tenths = { system: units, rounding: "tenths" } as const;
  const metric = units === "metric";
  // In metric over a metre: three digits are wider than "0.9–73 cm".
  const [low, high] = metric ? [48.8, 58.8] : [18.8, 28.8];
  const block = snowBlockWords(
    { from: 0, to: 6, models: [], low: low!, high: high!, water: 8.88, ratio: 88, rain: 8.88 },
    units,
  );
  const visibility = metric ? ["16 km or more", "0.8 km"] : ["10 mi or more", "0.8 mi"];
  return {
    /** A snow total over the days shown, and the lowest to highest one. */
    snow: length(288.8, tenths),
    snowSpan: lengthRange(188.8, 288.8, tenths),
    snowMath: [
      stakeMathText(0.88, 0.88, 0, 28.8, units)!,
      // All the water, with the longer of its two endings: "part rain" and "all rain".
      stakeMathText(0.88, 0.8, 0.08, null, units)!,
    ],
    blockSpan: block.range!,
    blockWater: block.water!,
    blockRain: block.rain!,
    depthSpan: lengthRange(188, 288, { system: units, rounding: "whole" }),
    temperatureSpan: metric ? "-88 to -88" : "-88–-88",
    feelsLike: "feels like -88°",
    freezingSpan: metric ? "8,800–8,850" : "18,800–28,800",
    wind: "188",
    gustSpan: "188 to 288",
    /** The likely temperatures (MEDI-854). */
    temperatureBand: "-88 to -88",
    gusts: ["gusts 188–288", "gusts not given"],
    directions: [compassWord(225), compassWord(315)],
    sky: "Mostly cloudy",
    skyDetails: visibility.map((seen) => skyDetails({ ...longestSky, visibility: seen })!),
  };
}

/**
 * The longest text each readout can show at any hour (MEDI-620), by the reader's units, written by the
 * same functions as the readouts, so a reworded one keeps its room. The page lays them out unseen under
 * the text shown, so a block is always as tall as its longest text and nothing under it moves with the
 * stake. A list has one entry per wording. Digits all have one width, so any will do; the numbers
 * are longer than any forecast's. long-range-page.test.tsx checks every hour's text against them.
 */
export const LONGEST = { imperial: longestIn("imperial"), metric: longestIn("metric") } as const;

/** Space between the stake and its card, and the widest a card gets, in px. */
export const CARD_GAP = 14;
export const CARD_WIDTH = 190;

/** The px to keep free of the card at each edge of a chart, where its labels are held. */
export interface EdgeRoom {
  left: number;
  right: number;
}

/**
 * Where the card goes: right of the stake, or left of it before it would reach the labels at the
 * right edge (MEDI-622). With the stake among an edge's own labels, the card stops short of them
 * and so sits further from the stake than CARD_GAP. Null when the chart is too narrow for the card to clear both edges at
 * every hour, so whether a chart has a card depends on its width and never on the hour.
 */
export function cardBox(
  x: number,
  width: number,
  room: EdgeRoom,
): { left: number } | { right: number } | null {
  const reach = CARD_GAP + CARD_WIDTH;
  if (room.left + room.right + 2 * reach > width) return null;
  return x + reach <= width - room.right
    ? { left: Math.max(room.left, x + CARD_GAP) }
    : { right: Math.max(room.right, width - x + CARD_GAP) };
}

/** A day's snow from the lowest to the highest model, such as "0.7–7.9″". */
export function dayRangeText(day: SnowDay, units: UnitSystem = UNIT_SYSTEM): string {
  if (day.snow === null) return "No data";
  if (isNoSnow(day.snow)) return "No snow";
  return lengthRange(day.snow.low, day.snow.high, { system: units, rounding: "tenths" });
}

export interface TableRow {
  key: ModelKey | "average";
  name: string;
  /** One cell per day: rounded inches with the mark, "3.1″", or null for a dash. */
  cells: (string | null)[];
  /** The same day's water to two decimals with the mark, rain included, or null for a dash. */
  water: (string | null)[];
}

/**
 * The snow by model table: every model by day, in `byName` order, each total rounded once, with its
 * water over the same hours. A last row gives the average of the models in consensus that have a snow total that day, and
 * the average water of those same models, so the row's two numbers describe one set of models.
 */
export function snowTable(days: SnowDay[], units: UnitSystem = UNIT_SYSTEM): TableRow[] {
  const snowText = snowIn(units);
  const water2 = (value: Value) =>
    value === null ? null : length(value, { system: units, kind: "water", rounding: "hundredths" });
  const first = days[0]?.byModel ?? [];
  const rows: TableRow[] = byName(first.map((b) => b.model)).map((model) => {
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

/** Steps between the labelled snow gridlines: the first whose `under` the scale's top is under. */
const SNOW_STEPS: Record<UnitSystem, { under: number; step: number }[]> = {
  imperial: [
    { under: 20, step: 5 },
    { under: 50, step: 10 },
    { under: Infinity, step: 20 },
  ],
  metric: [
    { under: 50, step: 10 },
    { under: 125, step: 25 },
    { under: 300, step: 50 },
    { under: Infinity, step: 100 },
  ],
};

/** Labelled snow gridlines above 0, as inches: every 5 in or 10 cm, or wider steps for a bigger storm. */
export function snowTicks(top: number, units: UnitSystem = UNIT_SYSTEM): number[] {
  // To hundredths, so 50 cm that went to inches and back is 50.
  const high = Number(measureIn("snow", top, units).toFixed(2));
  const { step } = SNOW_STEPS[units].find(({ under }) => high < under)!;
  return Array.from({ length: Math.floor(high / step) }, (_, k) =>
    measureFrom("snow", (k + 1) * step, units),
  );
}

/** Top of the snow scale, as inches: 10 in or 25 cm, or more for a bigger storm, in steps of 2 in or 5 cm. */
export function snowTop(highs: number[], units: UnitSystem = UNIT_SYSTEM): number {
  const high = Number(measureIn("snow", Math.max(0, ...highs), units).toFixed(6));
  const scale = units === "metric" ? { least: 25, step: 5 } : { least: 10, step: 2 };
  const top = high <= scale.least ? scale.least : Math.ceil(high / scale.step) * scale.step;
  return measureFrom("snow", top, units);
}

/** The marks on the stake's pole from 0 to the scale's top, as inches: one an inch, or one every 5 cm. */
export function poleMarks(top: number, units: UnitSystem = UNIT_SYSTEM): number[] {
  const step = units === "metric" ? 5 : 1;
  const count = Math.round(measureIn("snow", top, units) / step);
  return Array.from({ length: count + 1 }, (_, k) => measureFrom("snow", k * step, units));
}

/**
 * A snow depth scale, as inches: from 0 to a round number at or above the deepest value, at least 10 in
 * or 25 cm, so a thin pack doesn't fill it. Steps of 5, 10, 20, 50 or 100 up to 200 and past.
 */
export function depthDomain(
  highs: number[],
  units: UnitSystem = UNIT_SYSTEM,
): { domain: [number, number]; ticks: number[] } {
  const least = units === "metric" ? measureFrom("snow", 25, units) : 10;
  return roundDomain("snow", 0, Math.max(least, ...highs), 3, units);
}

const TEMPERATURE: Record<UnitSystem, { freezing: number; step: number; clear: number }> = {
  imperial: { freezing: 32, step: 10, clear: 12 },
  metric: { freezing: 0, step: 5, clear: 5 },
};

/**
 * The temperature row's scale, as °F: whole tens of °F or fives of °C, so the lines fill the row. Its
 * gridlines stay clear of the freezing line's own label. In °C a scale with no such gridline, -5 to 0,
 * keeps its low end, so the row still has a number.
 */
export function temperatureScale(
  values: number[],
  units: UnitSystem = UNIT_SYSTEM,
): { domain: [number, number]; ticks: number[] } {
  const { freezing, step, clear } = TEMPERATURE[units];
  const shown = values.map((v) => measureIn("temperature", v, units));
  const low = Math.floor(Math.min(freezing, ...shown) / step) * step;
  const high = Math.ceil(Math.max(freezing, ...shown) / step) * step;
  // Every second step, but every step on a narrow scale in °C, where 10 and -10 can both be off it.
  const every = units === "metric" && high - low < 20 ? step : 2 * step;
  const ticks = Array.from({ length: (high - low) / step }, (_, k) => low + (k + 1) * step).filter(
    (t) => t % every === 0 && Math.abs(t - freezing) >= clear,
  );
  if (units === "metric" && ticks.length === 0 && low < freezing) ticks.push(low);
  const back = (t: number) => measureFrom("temperature", t, units);
  return { domain: [back(low), back(high)], ticks: ticks.map(back) };
}

/**
 * Label widths in px, each a little over the text measured in Chromium at the charts' 14 px label
 * size (2026-12-29): the widest scale labels are "60 mph" at 47.7 and "100 mph" at 56.5; "Freezing,
 * 32°F" is 87.5; "This point, 11,122 ft" is about 150; the snow total's long note is 209.2 and its
 * short one 124.2. stake.test.ts pins the note texts to their widths, so a reworded note fails until
 * its width is measured again.
 */
const SCALE_LABEL_WIDTH = 58;
/** "100 km/h" and "200 km/h" are 62 (measured 2027-01-02). The other metric labels are narrower than these. */
const KMH_LABEL_WIDTH = 66;
const FREEZING_LABEL_WIDTH = 100;
const ELEVATION_LABEL_WIDTH = 160;
/** The snow total's notes, longest first: the first with room is drawn (the long one never on phones). */
export const SOLID_NOTES = [
  { text: "Every model has at least this much", width: 215 },
  { text: "Every model has this", width: 128 },
] as const;
/** How far a left-edge label sits from the chart's left edge. */
export const LABEL_INSET = 4;

const SCALE_ROOM = LABEL_INSET + SCALE_LABEL_WIDTH;
const WIND_ROOM: Record<UnitSystem, number> = {
  imperial: SCALE_ROOM,
  metric: LABEL_INSET + KMH_LABEL_WIDTH,
};

/**
 * The room each chart's labels take at its edges (MEDI-622). Every label keeps one edge, whatever
 * hour is chosen: the scale's on the right, or on the left where the freezing label has the right;
 * line names on the right; the sky's row names on the left.
 */
export const edgeRoom = (units: UnitSystem = UNIT_SYSTEM): Readonly<Record<ChartId, EdgeRoom>> => ({
  snow: { left: 0, right: SCALE_ROOM },
  snowfall: { left: 0, right: SCALE_ROOM },
  temperature: { left: SCALE_ROOM, right: LABEL_INSET + FREEZING_LABEL_WIDTH },
  freezing: { left: SCALE_ROOM, right: LABEL_INSET + ELEVATION_LABEL_WIDTH },
  wind: { left: 0, right: WIND_ROOM[units] },
  sky: { left: NAME_ROOM, right: 0 },
  depth: { left: 0, right: SCALE_ROOM },
});

/**
 * The right edge for the snow total's note, "Every model has at least this much": the rightmost
 * spot where the solid shading under every model is `minHeight` px tall across the whole text.
 * `heights` is that shading's height at each `xs`. Null: no room for it.
 */
export function solidLabelRight(
  xs: number[],
  heights: (number | null)[],
  textWidth: number,
  minHeight: number,
): number | null {
  for (let i = xs.length - 1; i >= 0; i -= 1) {
    const right = xs[i]! - 10;
    const left = right - textWidth;
    if (left < 0) break;
    const inside = xs.flatMap((x, j) => (x >= left && x <= right ? [heights[j] ?? 0] : []));
    if (inside.length > 0 && inside.every((h) => h >= minHeight)) return right;
  }
  return null;
}
