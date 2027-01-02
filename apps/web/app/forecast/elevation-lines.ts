// The other elevations' lines on the snow total chart (MEDI-653): the models' average snow at each,
// against the average at the elevation shown. Pure functions only.
import { UNIT_SYSTEM, type UnitSystem } from "../../lib/units";
import { feetText } from "../areas/elevations";
import { mean, toModelSeries, type ApiForecast, type HourlyForecast, type Value } from "./forecast";
import { RANGES } from "./hour-by-hour";

/** The most hours the charts show. */
const CHART_HOURS = RANGES[2] * 24;

/** Another elevation's snow totals by model, for its line on the snow total chart. */
export interface ElevationLine {
  feet: number;
  /** The first hour the totals start from: they are drawn only on a chart with the same one. */
  from: string;
  models: { id: string; snowTotal: Value[] }[];
}

/** The line's data, over the hours the charts can show and to hundredths, to send less. */
export function elevationLine(feet: number, forecast: ApiForecast): ElevationLine {
  return {
    feet,
    from: forecast.hourly.times[0] ?? "",
    models: toModelSeries(forecast)
      .filter((m) => m.inConsensus)
      .map(({ id, snowTotal }) => ({
        id,
        snowTotal: snowTotal
          .slice(0, CHART_HOURS)
          .map((v) => (v === null ? null : Math.round(v * 100) / 100)),
      })),
  };
}

/** One other elevation's average snow total at each of the chart's hours. */
export interface ElevationTotals {
  feet: number;
  /** "12,500 ft". */
  name: string;
  values: Value[];
}

/**
 * Each other elevation's average total over the models drawn, so it compares with the chart's own
 * average. A line that starts at another hour, from a forecast loaded at another time, is left out.
 */
export function elevationTotals(
  lines: readonly ElevationLine[],
  { times, models }: Pick<HourlyForecast, "times" | "models">,
  units: UnitSystem = UNIT_SYSTEM,
): ElevationTotals[] {
  const drawn = new Set(models.filter((m) => m.inConsensus).map((m) => m.id));
  return lines
    .filter((line) => line.from === times[0])
    .map((line) => {
      const shown = line.models.filter((m) => drawn.has(m.id));
      const values = times.map((_, i) => {
        const present = shown.flatMap((m) => m.snowTotal[i] ?? []);
        return present.length > 0 ? mean(present) : null;
      });
      return { feet: line.feet, name: feetText(line.feet, units), values };
    });
}

/** How far along the chart each line's name sits, clear of the model names at the right edge. */
const NAME_AT = [0.4, 0.7];

/**
 * Where to write each line's name: on the line, above it for a higher elevation than the one shown and
 * below it for a lower one, so it keeps off this elevation's own. A line that stops before its place is
 * named where it stops; one with no value has no name.
 */
export function elevationNames(
  others: readonly ElevationTotals[],
  shownFeet: number,
): { name: string; hour: number; total: number; above: boolean }[] {
  return others.flatMap(({ feet, name, values }, i) => {
    const wanted = Math.floor(values.length * NAME_AT[i % NAME_AT.length]!);
    const hour = values.findLastIndex((v, at) => v !== null && at <= wanted);
    const total = values[hour];
    return total == null ? [] : [{ name, hour, total, above: feet > shownFeet }];
  });
}
