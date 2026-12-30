// The raw snow and water total under the snow by model table, and the total adjusted for terrain
// beside it (MEDI-358). The API works out the factors and the adjusted hours (ADR-0183); this only
// adds them up. No React, no clock.

import {
  mean,
  spread,
  type ApiForecast,
  type ApiHourlyModel,
  type ModelInfo,
  type SnowDay,
  type Value,
} from "./forecast";

/** Snow and water in inches. Water is null, never 0, when a counted day has none. */
export interface SnowTotal {
  snow: number;
  water: Value;
}

export interface TerrainAdjustment {
  /** The station the factors came from. */
  stationName: string;
  total: SnowTotal;
  /** The models whose adjusted hours are in the total, each with its factor, in the page's order. */
  factors: { model: ModelInfo; factor: number }[];
  /** Models in the total with no usable factor: their raw numbers count. */
  unadjusted: ModelInfo[];
}

export interface ForecastTotals {
  /** Days added up: the table's days up to the first with no model total. */
  days: number;
  raw: SnowTotal;
  /** Null when the forecast has no usable factor or names no station. */
  adjustment: TerrainAdjustment | null;
}

/** One model's snow and water for one day. */
type DayAmount = { snow: number; water: Value };

/** The day averages added up, as the table's Average row gives them, before rounding. */
function addUp(days: DayAmount[][]): SnowTotal {
  let snow = 0;
  let water: Value = 0;
  for (const models of days) {
    snow += mean(models.map((m) => m.snow));
    const dayWater: Value =
      spread(
        models.map((m) => m.water),
        mean,
      )?.middle ?? null;
    water = water === null || dayWater === null ? null : water + dayWater;
  }
  return { snow, water };
}

/** A model's adjusted snow and water on a date, or null when it has none for any of its hours. */
function adjustedDay(
  data: ApiHourlyModel | undefined,
  times: string[],
  date: string,
): DayAmount | null {
  let snow = 0;
  let water = 0;
  for (let i = 0; i < times.length; i++) {
    if (!times[i]!.startsWith(date)) continue;
    const s = data?.adjustedSnowfall?.[i] ?? null;
    const w = data?.adjustedPrecipitation?.[i] ?? null;
    if (s === null || w === null) return null;
    snow += s;
    water += w;
  }
  return { snow, water };
}

/**
 * The totals over the table's days: the Average row added up, raw and adjusted. Both use the same
 * models each day, so the two differ only by the factors: a model with no factor counts with its
 * raw numbers in both. Null when the first day has no model total.
 */
export function forecastTotals(forecast: ApiForecast, days: SnowDay[]): ForecastTotals | null {
  const gap = days.findIndex((d) => d.snow === null);
  const counted = gap < 0 ? days : days.slice(0, gap);
  if (counted.length === 0) return null;

  const { times, models } = forecast.hourly;
  const factors = new Map<string, { model: ModelInfo; factor: number }>();
  const inTotal = new Map<string, ModelInfo>();
  const raw: DayAmount[][] = [];
  const adjusted: DayAmount[][] = [];
  for (const day of counted) {
    const rawDay: DayAmount[] = [];
    const adjustedModels: DayAmount[] = [];
    for (const { model, total, water } of day.byModel) {
      if (!model.inConsensus || total === null) continue;
      inTotal.set(model.id, model);
      const own = { snow: total, water };
      const data = models.find((m) => m.model === model.id);
      const factor = data?.adjustmentFactor;
      const changed = factor === undefined ? null : adjustedDay(data, times, day.date);
      if (factor !== undefined && changed) factors.set(model.id, { model, factor });
      rawDay.push(own);
      adjustedModels.push(changed ?? own);
    }
    raw.push(rawDay);
    adjusted.push(adjustedModels);
  }

  const stationName = forecast.adjustment?.stationName?.trim() ?? "";
  const usable =
    forecast.adjustment?.status === "adjusted" && stationName !== "" && factors.size > 0;
  return {
    days: counted.length,
    raw: addUp(raw),
    adjustment: usable
      ? {
          stationName,
          total: addUp(adjusted),
          factors: [...factors.values()],
          unadjusted: [...inTotal.values()].filter((m) => !factors.has(m.id)),
        }
      : null,
  };
}

/** A factor to two decimals: "0.82". */
export function factorText(factor: number): string {
  return factor.toFixed(2);
}

/** "× 0.82, from Red Mountain Pass", or the lowest to highest when the models' factors differ. */
export function factorLine({ factors, stationName }: TerrainAdjustment): string {
  const all = factors.map((f) => f.factor);
  const low = factorText(Math.min(...all));
  const high = factorText(Math.max(...all));
  const range = low === high ? `× ${low}` : `× ${low} to ${high} by model`;
  return `${range}, from ${stationName}`;
}

export const NO_ADJUSTMENT = "No terrain adjustment is available here.";
