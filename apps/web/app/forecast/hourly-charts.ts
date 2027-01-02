// Pure rules for the charts MEDI-303 adds to the hourly section: snowfall per 6 hours, feels-like,
// freezing level, gusts by model and sky (docs/features/forecast-charts.md). No React, so the
// blocks, the readings and the words are unit tested here. A missing value is never drawn or read
// as 0: a model with no value is left out of the chart and its reading.

import {
  elevation,
  elevationUnit,
  length,
  lengthRange,
  measureIn,
  temperature,
  UNIT_SYSTEM,
  type UnitSystem,
} from "../../lib/units";
import { listWords, mean, type HourlyForecast, type ModelSeries, type Value } from "./forecast";

/** Hours in a block of the snowfall chart, and in a cell of the sky chart. */
export const SNOW_BLOCK_HOURS = 6;
export const SKY_CELL_HOURS = 3;

/** A run of hours from `from` up to, not including, `to`. */
export interface HourBlock {
  from: number;
  to: number;
}

/**
 * The hours cut into blocks that start at local hours divisible by `size` (midnight, 6 AM, noon and
 * 6 PM for 6). The first and last blocks may be shorter when the forecast starts or ends mid-block.
 */
export function hourBlocks(times: string[], size: number): HourBlock[] {
  const blocks: HourBlock[] = [];
  times.forEach((time, i) => {
    const hour = Number(time.slice(11, 13));
    const last = blocks.at(-1);
    if (!last || hour % size === 0) blocks.push({ from: i, to: i + 1 });
    else last.to = i + 1;
  });
  return blocks;
}

/** The block holding `hour`, or null when none does. */
export function blockAt<T extends HourBlock>(blocks: T[], hour: number): T | null {
  return blocks.find((b) => hour >= b.from && hour < b.to) ?? null;
}

/** The sum of `values` over the block, or null when any hour has no value: a gap is never 0. */
export function blockSum(values: Value[], block: HourBlock): Value {
  let total = 0;
  for (let i = block.from; i < block.to; i += 1) {
    const v = values[i] ?? null;
    if (v === null) return null;
    total += v;
  }
  return total;
}

export interface SnowBlock extends HourBlock {
  /** Each model's snow over the block, only models with a value at every hour of it. */
  models: { model: ModelSeries; snow: number; rain: Value }[];
  /** Lowest and highest snow of the models in consensus that have the block; null when none do. */
  low: Value;
  high: Value;
  /** The average of the models' snow water over the block, in inches of water; null when unknown. */
  water: Value;
  /** The block's average snow ratio, inches of snow per inch of water; null when the API sent none. */
  ratio: Value;
  /** The most rain any model has in the block, in inches of water; null when no model says. */
  rain: Value;
}

/**
 * The snowfall chart's blocks (MEDI-303): for each 6 hours, each model's snow, the lowest and the
 * highest of the models in consensus, the average water and snow ratio, and the most rain any model
 * has. Pass the shown models: a hidden line leaves the bars too.
 */
export function snowBlocks(hourly: HourlyForecast): SnowBlock[] {
  return hourBlocks(hourly.times, SNOW_BLOCK_HOURS).map((block) => {
    const models = hourly.models.flatMap((model) => {
      const snow = blockSum(
        model.hours.map((h) => h.snowfall),
        block,
      );
      if (snow === null) return [];
      return [
        {
          model,
          snow,
          rain: blockSum(
            model.hours.map((h) => h.rainWater),
            block,
          ),
        },
      ];
    });
    const counted = models.filter((m) => m.model.inConsensus).map((m) => m.snow);
    const rains = models.flatMap((m) => (m.rain === null ? [] : [m.rain]));
    const ratios = hourly.snowRatio
      .slice(block.from, block.to)
      .filter((r): r is number => r !== null);
    return {
      ...block,
      models,
      low: counted.length ? Math.min(...counted) : null,
      high: counted.length ? Math.max(...counted) : null,
      water: blockSum(hourly.snowWater, block),
      ratio: ratios.length ? mean(ratios) : null,
      rain: rains.length ? Math.max(...rains) : null,
    };
  });
}

const roundsToZero = (value: number, digits: number) => Number(value.toFixed(digits)) === 0;

export interface SnowBlockWords {
  /** "1.5–3.0″", or null for a dash when no model has the block. */
  range: string | null;
  /** "Water in it: about 0.20″, at 12 to 1", or null when the block is dry or its water unknown. */
  water: string | null;
  /** "rain up to 0.05″", or null when no model has rain in the block. */
  rain: string | null;
}

/** The snowfall chart's reading for one block. */
export function snowBlockWords(
  block: SnowBlock | null,
  units: UnitSystem = UNIT_SYSTEM,
): SnowBlockWords {
  if (!block) return { range: null, water: null, rain: null };
  const waterMark = (inches: number) =>
    length(inches, { system: units, kind: "water", rounding: "hundredths" });
  const range =
    block.low === null || block.high === null
      ? null
      : lengthRange(block.low, block.high, { system: units, rounding: "tenths" });
  const water =
    block.water === null || roundsToZero(block.water, 2)
      ? null
      : `Water in it: about ${waterMark(block.water)}${
          block.ratio === null ? "" : `, at ${Math.round(block.ratio)} to 1`
        }`;
  const rain =
    block.rain === null || roundsToZero(block.rain, 2)
      ? null
      : `rain up to ${waterMark(block.rain)}`;
  return { range, water, rain };
}

/** "feels like 16°", or null when the point has no feels-like value for the hour. */
export function feelsLikeText(value: Value, units: UnitSystem = UNIT_SYSTEM): string | null {
  return value === null ? null : `feels like ${temperature(value, units)}`;
}

/** The models that send a value for `pick` at some hour, in the API's order. */
export function modelsWith(
  hourly: HourlyForecast,
  pick: (h: ModelSeries["hours"][number]) => Value,
): ModelSeries[] {
  return hourly.models.filter((m) => m.hours.some((h) => pick(h) !== null));
}

/** The models whose freezing level the chart draws: GFS, ICON and RRFS today. */
export const freezingModels = (hourly: HourlyForecast) =>
  modelsWith(hourly, (h) => h.freezingLevel);

/** The models whose gusts the chart draws: every model but the two AI models today. */
export const gustModels = (hourly: HourlyForecast) => modelsWith(hourly, (h) => h.gust);

/** A freezing level to the nearest 100 ft or 50 m, with a thousands comma: "9,800 ft", "3,000 m". */
export function levelText(feet: number, units: UnitSystem = UNIT_SYSTEM): string {
  const step = units === "metric" ? 50 : 100;
  const level = Math.round(measureIn("elevation", feet, units) / step) * step;
  return `${level.toLocaleString("en-US")} ${elevationUnit(units)}`;
}

/** The dashed line's label: "This point, 11,122 ft", the point's own elevation, not rounded. */
export function elevationLabel(feet: number, units: UnitSystem = UNIT_SYSTEM): string {
  return `This point, ${elevation(feet, units)}`;
}

/**
 * The note under the gust chart naming the models with no gusts, built from what came back:
 * "AIFS and AIGFS send no gusts, so they have no line." Null when every model has gusts.
 */
export function noGustNote(hourly: HourlyForecast): string | null {
  const without = hourly.models.filter((m) => !m.hours.some((h) => h.gust !== null));
  if (without.length === 0) return null;
  const verb = without.length === 1 ? "sends" : "send";
  const them = without.length === 1 ? "it has" : "they have";
  return `${listWords(without.map((m) => m.name))} ${verb} no gusts, so ${them} no line.`;
}

/** The sky's three rows, top to bottom as the chart draws them. */
export const SKY_LEVELS = [
  { key: "cloudHigh", name: "High" },
  { key: "cloudMid", name: "Middle" },
  { key: "cloudLow", name: "Low" },
] as const satisfies readonly { key: keyof HourlyForecast; name: string }[];

export interface SkyCell extends HourBlock {
  /** Average cloud cover over the cell's hours, in percent; null when no hour has a value. */
  cover: Value;
}

/** One row of the sky chart: 3-hour cells of one level's average cloud cover. */
export function skyCells(times: string[], cover: Value[]): SkyCell[] {
  return hourBlocks(times, SKY_CELL_HOURS).map((block) => {
    const present = cover.slice(block.from, block.to).filter((v): v is number => v !== null);
    return { ...block, cover: present.length ? mean(present) : null };
  });
}

/**
 * The sky word for an hour from its cloud at three levels, in eighths of the sky as forecasters
 * count it: 0 to 2 eighths "Mostly clear", 3 to 5 "Partly cloudy", 6 and 7 "Mostly cloudy", 8
 * "Overcast". The cover is the cloudiest level's, since layers can overlap. Null when no level has a
 * value.
 */
export function skyWord(low: Value, mid: Value, high: Value): string | null {
  const present = [low, mid, high].filter((v): v is number => v !== null);
  if (present.length === 0) return null;
  const eighths = Math.round(Math.max(...present) / 12.5);
  if (eighths <= 2) return "Mostly clear";
  if (eighths <= 5) return "Partly cloudy";
  if (eighths <= 7) return "Mostly cloudy";
  return "Overcast";
}

const FEET_PER_MILE = 5280;

/**
 * Visibility in feet as miles or kilometres: "10 mi or more", "6 mi", "0.4 mi", or "16 km or more", "10 km",
 * "0.6 km". Null when unknown.
 */
export function visibilityText(feet: Value, units: UnitSystem = UNIT_SYSTEM): string | null {
  if (feet === null) return null;
  const miles = feet / FEET_PER_MILE;
  const metric = units === "metric";
  const unit = metric ? "km" : "mi";
  if (miles >= 10) return `${metric ? 16 : 10} ${unit} or more`;
  const far = metric ? measureIn("elevation", feet, units) / 1000 : miles;
  return `${far >= 1 ? Math.round(far) : Number(far.toFixed(1))} ${unit}`;
}

/** The sky chart's reading at one hour, each part null when the point has no value. */
export interface SkyReading {
  word: string | null;
  precipChance: string | null;
  humidity: string | null;
  visibility: string | null;
}

export function skyReading(
  hourly: HourlyForecast,
  hour: number,
  units: UnitSystem = UNIT_SYSTEM,
): SkyReading {
  const at = (values: Value[]) => values[hour] ?? null;
  const percent = (v: Value) => (v === null ? null : `${Math.round(v)}%`);
  return {
    word: skyWord(at(hourly.cloudLow), at(hourly.cloudMid), at(hourly.cloudHigh)),
    precipChance: percent(at(hourly.precipChance)),
    humidity: percent(at(hourly.humidity)),
    visibility: visibilityText(at(hourly.visibility), units),
  };
}

/**
 * The sky's text line: "Chance of precipitation 80%, humidity 95%, visibility 2 mi". Parts the
 * point has no value for are left out; null when it has none.
 */
export function skyDetails(sky: SkyReading): string | null {
  const parts = [
    sky.precipChance === null ? null : `chance of precipitation ${sky.precipChance}`,
    sky.humidity === null ? null : `humidity ${sky.humidity}`,
    sky.visibility === null ? null : `visibility ${sky.visibility}`,
  ].filter((p): p is string => p !== null);
  if (parts.length === 0) return null;
  const text = parts.join(", ");
  return text.charAt(0).toUpperCase() + text.slice(1);
}

/**
 * Whether a large readout is zero, such as "0.00″", "0 mph" or "0.0–0.0″": every digit in it is 0.
 * The page draws it at normal size, so an empty hour doesn't shout.
 */
export function isZeroReading(text: string | null): boolean {
  return text !== null && /\d/.test(text) && !/[1-9]/.test(text);
}
