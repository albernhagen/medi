// The weather row at the top of the hourly charts (MEDI-427; docs/features/forecast-charts.md):
// one symbol per 3 hours saying whether it snows, rains, is cloudy or clear. Pure rules, no React,
// so each condition is unit tested here. A missing value is never read as dry or clear: a cell with
// nothing to go on has no condition.

import { dayName, spread, type HourlyForecast, type ModelSeries, type Value } from "./forecast";
import { blockAt, hourBlocks, type HourBlock } from "./hourly-charts";
import { clockWords } from "./stake";
import { isSnowyHour } from "./storm";

export type WeatherKind =
  | "clear"
  | "partly-cloudy"
  | "cloudy"
  | "fog"
  | "light-snow"
  | "snow"
  | "heavy-snow"
  | "rain"
  | "rain-and-snow"
  | "thunder";

/** Each condition in words: the cell's accessible name and the reading at the stake. */
export const WEATHER_WORDS: Record<WeatherKind, string> = {
  clear: "Clear",
  "partly-cloudy": "Partly cloudy",
  cloudy: "Cloudy",
  fog: "Fog",
  "light-snow": "Light snow",
  snow: "Snow",
  "heavy-snow": "Heavy snow",
  rain: "Rain",
  "rain-and-snow": "Rain and snow",
  thunder: "Thunder",
};

/** Hours in a cell when the row has room: one symbol per 3 hours. */
export const WEATHER_CELL_HOURS = 3;
/** The narrowest cell, in px, that holds a symbol with a little room either side. */
export const WEATHER_CELL_MIN_PX = 12;
/** Below this middle snowfall per hour, in inches, a snowy cell is light snow. */
export const LIGHT_SNOW_INCHES = 0.25;
/** At or above this middle snowfall per hour, in inches, a snowy cell is heavy snow. */
export const HEAVY_SNOW_INCHES = 1;
/** An hour is rainy when the middle of the models has at least this much rain, in inches of water. */
export const RAIN_HOUR_INCHES = 0.01;
/** Visibility under 1 km, in feet, is fog. */
export const FOG_FEET = 3281;
/** Open-Meteo's weather codes (WMO) for fog and for thunderstorms. */
const FOG_CODES = new Set([45, 48]);
const THUNDER_CODES = new Set([95, 96, 99]);

/**
 * How many hours each cell covers at this many px per hour: 3 when a 3-hour cell is wide enough for
 * a symbol, else 6, 12 or 24, so cells always start at midnight and line up with the midnight lines.
 */
export function weatherCellHours(pixelsPerHour: number): number {
  for (const hours of [WEATHER_CELL_HOURS, 6, 12]) {
    if (hours * pixelsPerHour >= WEATHER_CELL_MIN_PX) return hours;
  }
  return 24;
}

const middleOf = (values: Value[]) => spread(values)?.middle ?? null;

/** The middle of the models has at least RAIN_HOUR_INCHES of rain in the hour. */
export function isRainyHour(models: ModelSeries[], i: number): boolean {
  const rain = middleOf(models.map((m) => m.hours[i]?.rainWater ?? null));
  return rain !== null && rain >= RAIN_HOUR_INCHES;
}

/**
 * The condition over a run of hours, from the models in consensus (snow, rain) and the point's own
 * values (cloud, visibility and weather code, from Open-Meteo's best match). The worst weather in
 * the run wins: thunder, then rain and snow, snow, rain, fog, then the cloud. Snow uses the storm
 * headline's snowy hour: more than half of the models with a value have 0.05 in or more. Its
 * strength is the highest middle snowfall of the snowy hours. Null when no value says anything.
 */
export function weatherOver(hourly: HourlyForecast, block: HourBlock): WeatherKind | null {
  const models: ModelSeries[] = hourly.models.filter((m) => m.inConsensus);
  const hours = Array.from({ length: block.to - block.from }, (_, k) => block.from + k);
  const code = (i: number) => hourly.weatherCode[i] ?? null;
  if (hours.some((i) => THUNDER_CODES.has(code(i) ?? -1))) return "thunder";
  const snowy = hours.filter((i) => isSnowyHour(models, i));
  const rainy = hours.some((i) => isRainyHour(models, i));
  if (snowy.length > 0 && rainy) return "rain-and-snow";
  if (snowy.length > 0) {
    const rate = Math.max(
      ...snowy.map((i) => middleOf(models.map((m) => m.hours[i]?.snowfall ?? null)) ?? 0),
    );
    if (rate >= HEAVY_SNOW_INCHES) return "heavy-snow";
    return rate < LIGHT_SNOW_INCHES ? "light-snow" : "snow";
  }
  if (rainy) return "rain";
  // Fog when more than half of the hours that say anything are foggy.
  const fogSays = hours.flatMap((i) => {
    const c = code(i);
    const seen = hourly.visibility[i] ?? null;
    if (c === null && seen === null) return [];
    return [(c !== null && FOG_CODES.has(c)) || (seen !== null && seen < FOG_FEET)];
  });
  if (fogSays.length > 0 && fogSays.filter(Boolean).length * 2 > fogSays.length) return "fog";
  // Cloud as the sky chart counts it: the cloudiest level, in eighths of the sky.
  const cover = hours.flatMap((i) => {
    const levels = [hourly.cloudLow[i], hourly.cloudMid[i], hourly.cloudHigh[i]].filter(
      (v): v is number => v !== null && v !== undefined,
    );
    return levels.length ? [Math.max(...levels)] : [];
  });
  if (cover.length === 0) return null;
  const eighths = Math.round(cover.reduce((a, b) => a + b, 0) / cover.length / 12.5);
  if (eighths <= 2) return "clear";
  return eighths <= 5 ? "partly-cloudy" : "cloudy";
}

export interface WeatherCell extends HourBlock {
  kind: WeatherKind | null;
  /** The cell's middle falls in a night column: clear and partly cloudy show the moon. */
  night: boolean;
}

/** Whether the middle of the block falls inside a night column. */
export function isNightBlock(nights: [number, number][], block: HourBlock): boolean {
  const middle = (block.from + block.to) / 2;
  return nights.some(([from, to]) => middle >= from && middle < to);
}

/**
 * The blocks with a short first or last block, under `minHours` long because the forecast starts or
 * ends mid-block, joined to its neighbour: a cell too narrow for a symbol would spill into the next.
 */
export function joinShortEnds(blocks: HourBlock[], minHours: number): HourBlock[] {
  const out = blocks.map((b) => ({ ...b }));
  if (out.length > 1 && out[0]!.to - out[0]!.from < minHours) {
    const first = out.shift()!;
    out[0]!.from = first.from;
  }
  if (out.length > 1 && out.at(-1)!.to - out.at(-1)!.from < minHours) {
    const last = out.pop()!;
    out.at(-1)!.to = last.to;
  }
  return out;
}

/**
 * The row's cells, `size` hours each from local midnight, with their condition and night. A first
 * or last cell shorter than `minHours` joins its neighbour.
 */
export function weatherCells(
  hourly: HourlyForecast,
  nights: [number, number][],
  size: number = WEATHER_CELL_HOURS,
  minHours = 1,
): WeatherCell[] {
  return joinShortEnds(hourBlocks(hourly.times, size), minHours).map((block) => ({
    ...block,
    kind: weatherOver(hourly, block),
    night: isNightBlock(nights, block),
  }));
}

/** The condition in words, or "No data" for a cell with nothing to go on. */
export function weatherWord(kind: WeatherKind | null): string {
  return kind === null ? "No data" : WEATHER_WORDS[kind];
}

/**
 * A cell's accessible name: "Fri 3 AM to 6 AM: Light snow". A cell of 24 hours or more, or one that
 * runs past midnight, names its end day too: "Fri 12 AM to Sat 12 AM: Snow".
 */
export function weatherCellName(times: string[], cell: WeatherCell): string {
  const start = times[cell.from] ?? "";
  const date = start.slice(0, 10);
  const from = Number(start.slice(11, 13));
  const end = from + (cell.to - cell.from);
  const to = end % 24;
  const day = dayName(date).slice(0, 3);
  let toDay = "";
  if (end > 24 || cell.to - cell.from >= 24) {
    const next = new Date(`${date}T00:00:00Z`);
    next.setUTCDate(next.getUTCDate() + Math.floor(end / 24));
    toDay = `${dayName(next.toISOString().slice(0, 10)).slice(0, 3)} `;
  }
  return `${day} ${clockWords(from)} to ${toDay}${clockWords(to)}: ${weatherWord(cell.kind)}`;
}

/** The row's reading at the stake: the condition in words and the chance of precipitation. */
export interface WeatherReading {
  word: string | null;
  /** "Chance of precipitation 80%", or null when the page has no chance for the hour. */
  chance: string | null;
}

const chanceWords = (percent: number) => `Chance of precipitation ${Math.round(percent)}%`;

/** The row's longest readings, so its block keeps one height (MEDI-620; LONGEST in stake.ts). */
export const LONGEST_WEATHER = {
  words: [WEATHER_WORDS["partly-cloudy"], WEATHER_WORDS["rain-and-snow"]],
  chance: chanceWords(100),
};

export function weatherReading(
  cells: WeatherCell[],
  precipChance: Value[],
  hour: number,
): WeatherReading {
  const cell = blockAt(cells, hour);
  const chance = precipChance[hour] ?? null;
  return {
    word: cell?.kind ? WEATHER_WORDS[cell.kind] : null,
    chance: chance === null ? null : chanceWords(chance),
  };
}
