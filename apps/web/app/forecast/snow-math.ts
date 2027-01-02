// Every sentence the forecast page uses to explain how water becomes snow (MEDI-327, ADR-0109), and
// the word for what kind of snow it is (MEDI-426). The words follow the API's ratio and source
// values, so a change to the method in apps/api/internal/weather/snowratio.go needs only that file
// and this one. The snow type's limits are also in apps/api/internal/weather/snowtype.go, for the
// daily email: snow-math.test.ts fails when the two differ. No React.

import { listWords, mean, median, type SnowRatioSource, type Value } from "./forecast";
import { factorText, NO_ADJUSTMENT, type TerrainAdjustment } from "./terrain-adjustment";
import {
  fullTemperature,
  hourWater,
  length,
  measureFrom,
  UNIT_SYSTEM,
  type UnitSystem,
} from "../../lib/units";
import { feetText } from "../areas/elevations";

export const SNOW_MATH_TITLE = "How snow is worked out";

/** What the page calls all the water, where a chart or table of it stays (MEDI-426). */
export const WATER_LABEL = "Water (rain and melted snow)";

const WATER_MAKES: Record<UnitSystem, string> = {
  imperial: "an inch of water makes about 10 to 20 inches",
  metric: "a millimetre of water makes about 1 to 2 centimetres",
};

/** Why a chart or table of water shows smaller numbers than the snow, in one sentence (MEDI-426). */
export const waterNote = (units: UnitSystem = UNIT_SYSTEM) =>
  `Water is smaller than snow because ${WATER_MAKES[units]} of snow.`;
/** The same for a season's pack, which settles to far less than the new snow it came from. */
export const settledWaterNote = (units: UnitSystem = UNIT_SYSTEM) =>
  `Water is smaller than depth because ${WATER_MAKES[units]} of new snow, which then settles.`;

/** A day whose highest model has less snow than this, in inches, says "No snow". */
export const NO_SNOW_BELOW = 0.3;
/** With less middle snow than this, in inches, there is no snow type word. */
export const SNOW_TYPE_MIN_INCHES = 0.5;
/**
 * With at least this much middle rain, in inches of water, the word is about rain. The middle is the
 * median, as on the weather row, so one model's rain doesn't turn a snowy day into a rainy one.
 */
export const RAIN_MIN_INCHES = 0.01;
/** The snow type words, wettest first: each is for a snow ratio under its limit. */
export const SNOW_TYPES = [
  { word: "Wet", under: 8 },
  { word: "Dense", under: 11 },
  { word: "Average", under: 15 },
  { word: "Light", under: 20 },
  { word: "Very light", under: Infinity },
] as const;

/** One model's snow over a day or storm in inches, and the water that fell as snow and as rain. */
export interface SnowAndWater {
  snow: number;
  snowWater: Value;
  rainWater: Value;
}

export interface SnowType {
  /** "Light", "Rain and snow". */
  word: string;
  /** "0.8″ of water at about 14 to 1 makes 11″ of snow". */
  line: string;
  /** The line's inches of snow per inch of water, 14; missing when the water is too little to say. */
  ratio?: number;
}

/** Water in the snow type's line: tenths, or hundredths under half an inch, where a tenth is a lot. */
const lineWater = (value: number, system: UnitSystem) =>
  length(value, { system, kind: "water", rounding: value < 0.5 ? "hundredths" : "tenths" });
/** Snow in the snow type's line: tenths, or whole inches from 10″. */
const lineSnow = (value: number, system: UnitSystem) =>
  length(value, { system, rounding: value < 10 ? "tenths" : "whole" });

/**
 * What kind of snow falls, in one word, and the numbers behind it in one sentence (MEDI-426). The
 * middle snow and water are the models' averages, as for every snow total, and the middle snow ratio
 * is one over the other, so the sentence adds up. With rain the word is "Rain and snow", or "Rain"
 * when the day says "No snow". Null with too little of either, or when no model says how much of its
 * water fell as snow.
 */
export function snowType(models: SnowAndWater[], units: UnitSystem = UNIT_SYSTEM): SnowType | null {
  if (models.length === 0) return null;
  const waterText = (value: number) => lineWater(value, units);
  const snowText = (value: number) => lineSnow(value, units);
  const rains = models.flatMap((m) => (m.rainWater === null ? [] : [m.rainWater]));
  const rain = rains.length > 0 ? median(rains) : 0;
  const rainy = rain >= RAIN_MIN_INCHES;
  if (rainy && Math.max(...models.map((m) => m.snow)) < NO_SNOW_BELOW) {
    return { word: "Rain", line: `${waterText(rain)} of rain and no snow` };
  }
  const enough = mean(models.map((m) => m.snow)) >= SNOW_TYPE_MIN_INCHES;
  if (!enough && !rainy) return null;

  const split = models.filter((m) => m.snowWater !== null);
  const water = split.length > 0 ? mean(split.map((m) => m.snowWater!)) : 0;
  const snow = mean((split.length > 0 ? split : models).map((m) => m.snow));
  // Water that would show as 0.00″ has no ratio worth giving.
  if (water < 0.005) {
    if (!rainy) return null;
    return {
      word: "Rain and snow",
      line: `${waterText(rain)} of rain and ${snowText(snow)} of snow`,
    };
  }
  // To hundredths, so 3.3″ from 0.3″ is 11, not 10.999.
  const ratio = Math.round((snow / water) * 100) / 100;
  const whole = Math.round(ratio);
  const line = `${waterText(water)} of water at about ${whole} to 1 makes ${snowText(snow)} of snow`;
  if (rainy) {
    return { word: "Rain and snow", line: `${waterText(rain)} of rain, and ${line}`, ratio: whole };
  }
  return { word: SNOW_TYPES.find((t) => ratio < t.under)!.word, line, ratio: whole };
}

/** Water rounded to hundredths, as the page shows it. */
const water2 = (value: number) => value.toFixed(2);

/** A ratio to one decimal, without a trailing ".0": 14.4, 12. */
const ratio1 = (value: number) => String(Number(value.toFixed(1)));

/**
 * The line under the snow chart's reading for the stake's hour: a worked example from the average of
 * the models' water, with the snow first and the water as what it is made from. "This hour's snow,
 * average of the models: 3.0″. Water in it: 0.21″, at 14.4 to 1". The ratio is shown to one decimal
 * and the snow is worked from the two numbers shown, so the line always adds up. It can still differ
 * a little from the average snow in the reading above, which is the average of each model's own snow
 * (NBM's is its own, not water times this ratio), so the line names what it starts from. When part
 * of the water is rain the sum would not add up, so it gives all the water and says "part rain" (or
 * "all rain") instead. Null when the hour is dry or the water is missing: a missing value is never
 * shown as 0. In metric the water is to a tenth of a millimetre: a whole one is too coarse for an hour.
 */
export function stakeMathText(
  water: Value,
  snowWater: Value,
  rainWater: Value,
  ratio: Value,
  units: UnitSystem = UNIT_SYSTEM,
): string | null {
  if (water === null || Number(water2(water)) === 0) return null;
  const shown = hourWater(water, units);
  const all = `${WATER_LABEL} this hour, average of the models: ${shown}`;
  if (rainWater !== null && Number(water2(rainWater)) > 0) {
    const allRain = snowWater !== null && Number(water2(snowWater)) === 0;
    return `${all}, ${allRain ? "all" : "part"} rain`;
  }
  // With no ratio, or no rain value to show the water is all snow, the sum can't be checked.
  if (ratio === null || rainWater === null) return all;
  const r = ratio1(ratio);
  const shownInches = measureFrom("water", Number.parseFloat(shown), units);
  const snow = length(shownInches * Number(r), { system: units, rounding: "tenths" });
  return `This hour's snow, average of the models: ${snow}. Water in it: ${shown}, at ${r} to 1`;
}

/** When Medi trusts NBM's own ratio, from snowratio.go. */
const nbmBlocks = (units: UnitSystem) =>
  `in 6-hour blocks cold and wet enough to trust it (${fullTemperature(28, units)} or colder, at least ${hourWater(0.05, units)} of water)`;

const SOURCE_WORDS: Record<Exclude<SnowRatioSource, "nbm">, string> = {
  temperature: "the models' middle temperature and the wind above the ground",
  default: "a default of 12, where no model had a temperature",
};

/**
 * Where an hour's ratio came from. On a forecast worked out at another elevation, fromFeet is the
 * place's own: NBM's ratio is for there, and the API changed it for the temperature (MEDI-815).
 */
function sourceWords(source: SnowRatioSource, fromFeet: number | null, units: UnitSystem): string {
  if (source !== "nbm") return SOURCE_WORDS[source];
  return fromFeet === null
    ? `NBM's own ratio, ${nbmBlocks(units)}`
    : `NBM's own ratio at ${feetText(fromFeet, units)}, changed for the temperature at this elevation, ${nbmBlocks(units)}`;
}

/** NBM and RRFS send their own snowfall; every other model's is made from its water. */
const sendsOwnSnow = (model: { key: string }) => model.key === "nbm" || model.key === "rrfs";

const hoursWord = (n: number) => `${n} ${n === 1 ? "hour" : "hours"}`;

/**
 * The explanation's paragraphs for the hours shown: snow = water × ratio, why the water is the
 * smaller number, why colder snow has a higher ratio and warm wind a lower one, where the ratio came from in these hours and
 * its range, that NBM's and RRFS's snow is their own (when they came back), and that water includes rain
 * and how it is split.
 * models are the ones that came back. fromFeet is the place's own elevation when the forecast is for
 * another one, else null.
 */
export function snowMathParagraphs(
  ratios: Value[],
  sources: (SnowRatioSource | null)[],
  span: string,
  models: { key: string; name: string }[],
  fromFeet: number | null,
  units: UnitSystem = UNIT_SYSTEM,
): string[] {
  const at = (fahrenheit: number) => fullTemperature(fahrenheit, units);
  const makes =
    units === "metric" ? "centimetres of snow one centimetre" : "inches of snow one inch";
  const counts = new Map<SnowRatioSource, number>();
  for (const s of sources) if (s !== null) counts.set(s, (counts.get(s) ?? 0) + 1);
  const parts = (["nbm", "temperature", "default"] as const)
    .filter((s) => counts.has(s))
    .map((s) => `${sourceWords(s, fromFeet, units)} for ${hoursWord(counts.get(s)!)}`);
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

  const senders = models.filter(sendsOwnSnow).map((m) => `${m.name}'s`);
  const whose = listWords(senders);
  const [own, each] = senders.length === 1 ? [`${whose} own`, "it"] : ["their own", "each"];
  const ownSnow =
    fromFeet === null
      ? `${whose} snow is ${own}: ${each} has its own ratio, and Medi doesn't change it.`
      : `${whose} snow starts from ${own} at ${feetText(fromFeet, units)}, and Medi changes it for the temperature at this elevation.`;

  const ownSplit =
    senders.length > 0 ? ` ${whose} split is ${senders.length === 1 ? "its" : "their"} own.` : "";

  return [
    `Snow is water times a snow ratio: the ${makes} of water makes. Most models send only water, so Medi works out a ratio for each hour and multiplies.`,
    `${waterNote(units)} For example, ${lineSnow(11.2, units)} of snow at 14 to 1. Water in it: ${lineWater(0.8, units)}.`,
    `Colder snow is lighter and fluffier, so the ratio is higher: about 15 at ${at(20)} or colder, 13 at ${at(25)}, 9 at ${at(30)} and 6 at ${at(34)} or warmer. Warm, strong wind just above the ground makes denser snow, so it can take up to 6 off, down to 5 at the lowest.`,
    where,
    senders.length > 0
      ? `${ownSnow} Every other model's snow is the snow part of its water times the hour's ratio.`
      : "Each model's snow is the snow part of its water times the hour's ratio.",
    `The water under each model's snow includes rain. Medi splits it by the models' middle temperature: all snow at ${at(32)} or colder, all rain at ${at(38)} or warmer, and a mix between.${ownSplit} Rain makes no snow, so water times the ratio can be more than the snow shown.`,
  ];
}

/**
 * How the total adjusted for terrain comes from the raw one (MEDI-358, ADR-0183): always what a
 * factor is and does, then this point's factors and station, or that there are none here.
 */
export function terrainMathParagraphs(adjustment: TerrainAdjustment | null): string[] {
  const method =
    "The total adjusted for terrain starts from the same forecast as the raw total. Medi multiplies each model's water by a factor: the water a nearby snow station measured over past days, divided by the water that model forecast. The snow part of the adjusted water times the same hourly ratio is the adjusted snow.";
  if (!adjustment) return [method, NO_ADJUSTMENT];
  const { factors, stationName, unadjusted } = adjustment;
  const each = listWords(factors.map((f) => `${factorText(f.factor)} for ${f.model.name}`));
  let here = `Here the ${factors.length === 1 ? "factor comes" : "factors come"} from ${stationName}: ${each}.`;
  if (unadjusted.length > 0) {
    const names = listWords(unadjusted.map((m) => m.name));
    here +=
      unadjusted.length === 1
        ? ` ${names} has no factor, so its raw numbers count in both totals.`
        : ` ${names} have no factor, so their raw numbers count in both totals.`;
  }
  // These send their own snowfall, but the API makes their adjusted snow with the hour's ratio.
  const own = factors.map((f) => f.model).filter(sendsOwnSnow);
  if (own.length === 0) return [method, here];
  return [
    method,
    `${here} The adjusted snow of ${listWords(own.map((m) => m.name))} uses the hourly ratio above, not the model's own, so it can change by more or less than the factor.`,
  ];
}

/** "the next 7 days" or "the next day". */
export function daysSpan(days: number): string {
  return days === 1 ? "the next day" : `the next ${days} days`;
}
