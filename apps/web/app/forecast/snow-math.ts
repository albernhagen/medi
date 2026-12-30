// Every sentence the forecast page uses to explain how water becomes snow (MEDI-327, ADR-0109). The
// words follow the API's ratio and source values, so a change to the method in
// apps/api/internal/weather/snowratio.go needs only that file and this one. No React.

import { listWords, type SnowRatioSource, type Value } from "./forecast";
import { length } from "../../lib/units";

export const SNOW_MATH_TITLE = "How snow is worked out";

/** Water rounded to hundredths, as the page shows it. */
const water2 = (value: number) => value.toFixed(2);

/** Water with its unit mark: "0.21″". */
const waterMark = (value: number) => length(value, { kind: "water", rounding: "hundredths" });

/** A ratio to one decimal, without a trailing ".0": 14.4, 12. */
const ratio1 = (value: number) => String(Number(value.toFixed(1)));

/**
 * The line under the snow chart's reading for the stake's hour: a worked example from the average of
 * the models' water. "0.21″ × 14.4 = 3.0″ of snow". The ratio is shown to one decimal and the
 * sum is worked from the two numbers shown, so the line always adds up. It can still differ a little
 * from the average snow in the reading above, which is the average of each model's own snow (NBM's is
 * its own, not water times this ratio), so the line names what it starts from. When part of the
 * water is rain the sum would not add up, so it says "0.30″, part rain" (or "all rain") instead.
 * Null when the hour is dry or the water is missing: a missing value is never shown as 0.
 */
export function stakeMathText(
  water: Value,
  snowWater: Value,
  rainWater: Value,
  ratio: Value,
): string | null {
  if (water === null || Number(water2(water)) === 0) return null;
  const w = water2(water);
  const shown = waterMark(water);
  const prefix = "This hour's water, average of the models: ";
  if (rainWater !== null && Number(water2(rainWater)) > 0) {
    const allRain = snowWater !== null && Number(water2(snowWater)) === 0;
    return `${prefix}${shown}, ${allRain ? "all" : "part"} rain`;
  }
  // With no ratio, or no rain value to show the water is all snow, the sum can't be checked.
  if (ratio === null || rainWater === null) return `${prefix}${shown}`;
  const r = ratio1(ratio);
  const snow = length(Number(w) * Number(r), { rounding: "tenths" });
  return `${prefix}${shown} × ${r} = ${snow} of snow`;
}

const SOURCE_WORDS: Record<SnowRatioSource, string> = {
  nbm: `NBM's own ratio, in 6-hour blocks cold and wet enough to trust it (28°F or colder, at least ${waterMark(0.05)} of water)`,
  temperature: "the models' middle temperature",
  default: "a default of 12, where no model had a temperature",
};

const hoursWord = (n: number) => `${n} ${n === 1 ? "hour" : "hours"}`;

/**
 * The explanation's paragraphs for the hours shown: snow = water × ratio, why colder snow has a
 * higher ratio, where the ratio came from in these hours and its range, that NBM's snow is its own
 * (when NBM came back), and that water includes rain.
 */
export function snowMathParagraphs(
  ratios: Value[],
  sources: (SnowRatioSource | null)[],
  span: string,
  hasNbm: boolean,
): string[] {
  const counts = new Map<SnowRatioSource, number>();
  for (const s of sources) if (s !== null) counts.set(s, (counts.get(s) ?? 0) + 1);
  const parts = (["nbm", "temperature", "default"] as const)
    .filter((s) => counts.has(s))
    .map((s) => `${SOURCE_WORDS[s]} for ${hoursWord(counts.get(s)!)}`);
  const present = ratios.filter((r): r is number => r !== null).map(Math.round);

  let where =
    parts.length > 0
      ? `Over ${span}, the ratio came from ${listWords(parts)}.`
      : `Over ${span}, the forecast didn't say where the ratio came from.`;
  if (present.length > 0) {
    const low = Math.min(...present);
    const high = Math.max(...present);
    where += low === high ? ` It is ${low} every hour.` : ` It runs from ${low} to ${high}.`;
  }

  return [
    "Snow is water times a snow ratio: the inches of snow one inch of water makes. Most models send only water, so Medi works out a ratio for each hour and multiplies.",
    "Colder snow is lighter and fluffier, so the ratio is higher: about 15 at 20°F or colder, 13 at 25°F, 9 at 30°F and 6 at 34°F or warmer.",
    where,
    hasNbm
      ? "NBM's snow is NBM's own: it has its own ratio, and Medi doesn't change it. Every other model's snow is the snow part of its water times the hour's ratio."
      : "Each model's snow is the snow part of its water times the hour's ratio.",
    "Water includes rain. In warm hours part of it falls as rain, which makes no snow, so water times the ratio can be more than the snow shown.",
  ];
}

/** "the next 7 days" or "the next day". */
export function daysSpan(days: number): string {
  return days === 1 ? "the next day" : `the next ${days} days`;
}
