/**
 * Lengths of snow, water and snow depth as Medi writes them (MEDI-424). The API sends inches; this
 * module is the one place that turns them into text, so a later setting can switch the written
 * values to metric by changing the system passed in. docs/features/length-units.md lists what a
 * metric switch still needs beyond this module (round chart scales and thresholds). Temperatures,
 * wind and elevations are at the end (MEDI-641, MEDI-897). Each account's own units come from the API's
 * GET /me; a caller passes them in and never keeps them in a shared variable, where two people's
 * requests would mix.
 *
 * Imperial: the double prime, no space, once after a range: 35″, 0.5″, 9–15″.
 * Metric: centimetres with a space (89 cm, 23–38 cm); water in millimetres (11 mm).
 */

/** The unit systems Medi can write. */
export type UnitSystem = "imperial" | "metric";

/**
 * What a call gets when it passes none, and a page whose account's units can't be read. It never
 * changes while the server runs: a page that follows an account's choice passes that in.
 */
export const UNIT_SYSTEM: UnitSystem = "imperial";

/** What the length measures: water is written in millimetres in metric, snow and depth in centimetres. */
export type LengthKind = "snow" | "water";

/**
 * How an inch value is rounded, as each place on the page already does:
 * - "people": one decimal under 1, whole numbers from there ("0.4", "6").
 * - "tenths": always one decimal ("3.1").
 * - "hundredths": always two decimals, for water ("0.11").
 * - "whole": whole numbers ("44").
 * Metric always rounds the "people" way, after converting.
 */
export type Rounding = "people" | "tenths" | "hundredths" | "whole";

export type LengthOptions = {
  system?: UnitSystem;
  kind?: LengthKind;
  rounding?: Rounding;
};

/** The inch mark: a double prime, U+2033. */
export const INCH = "″";

const CM_PER_INCH = 2.54;

/** "0.4", "6": one decimal under 1, whole numbers from there; a trailing ".0" is dropped. */
function peopleNumber(value: number): string {
  return value < 0.95 ? String(Number(value.toFixed(1))) : String(Math.round(value));
}

function rounded(value: number, rounding: Rounding): string {
  switch (rounding) {
    case "people":
      return peopleNumber(value);
    case "tenths":
      return value.toFixed(1);
    case "hundredths":
      return value.toFixed(2);
    case "whole":
      return String(Math.round(value));
  }
}

/** The metric unit for a kind of length, and how many of it make an inch. */
function metricUnit(kind: LengthKind): { unit: string; perInch: number } {
  return kind === "water"
    ? { unit: "mm", perInch: CM_PER_INCH * 10 }
    : { unit: "cm", perInch: CM_PER_INCH };
}

/** The number alone, rounded and converted for the system, with no unit: "35", "89". */
export function lengthNumber(inches: number, options: LengthOptions = {}): string {
  const { system = UNIT_SYSTEM, kind = "snow", rounding = "people" } = options;
  if (system === "imperial") return rounded(inches, rounding);
  return peopleNumber(inches * metricUnit(kind).perInch);
}

/** The unit as it follows a number: "″" in imperial, " cm" or " mm" in metric. */
export function unitSuffix(options: Pick<LengthOptions, "system" | "kind"> = {}): string {
  const { system = UNIT_SYSTEM, kind = "snow" } = options;
  return system === "imperial" ? INCH : ` ${metricUnit(kind).unit}`;
}

/**
 * A chart tick's label. The tick is an inch value picked for a round inch scale; the label is that
 * value in the system's unit, with the unit on the last (top) tick only: "5", "10″" or "13", "25 cm".
 * So an axis never shows an inch number beside a metric unit.
 */
export function tickLabel(
  inches: number,
  last: boolean,
  options: Pick<LengthOptions, "system" | "kind"> = {},
): string {
  const { system = UNIT_SYSTEM } = options;
  const number = system === "imperial" ? String(inches) : lengthNumber(inches, options);
  return last ? number + unitSuffix(options) : number;
}

/** One length with its unit: "35″", "0.5″", "89 cm", "11 mm". */
export function length(inches: number, options: LengthOptions = {}): string {
  return lengthNumber(inches, options) + unitSuffix(options);
}

/**
 * A range with the unit once, after the higher end: "9–15″", "23–38 cm". When both ends write the
 * same, one number: "6″". A lower end that rounds to zero is a plain 0: "0–0.1″" (MEDI-654).
 */
export function lengthRange(low: number, high: number, options: LengthOptions = {}): string {
  const l = lengthNumber(low, options);
  const h = lengthNumber(high, options);
  return (l === h ? h : `${Number(l) === 0 ? "0" : l}–${h}`) + unitSuffix(options);
}

/**
 * A range of whole numbers with no unit: "19–23", or "-5 to 3" below zero, where a dash would read as
 * another minus sign. When both ends round the same, one number: "21".
 */
function wholeRange(low: number, high: number): string {
  const l = Math.round(low);
  const h = Math.round(high);
  return l === h ? `${h}` : l < 0 ? `${l} to ${h}` : `${l}–${h}`;
}

const KM_PER_MILE = 1.609344;
const METRES_PER_FOOT = 0.3048;

export const feetToMetres = (feet: number): number => feet * METRES_PER_FOOT;
export const metresToFeet = (metres: number): number => metres / METRES_PER_FOOT;

function degreesIn(system: UnitSystem, fahrenheit: number): number {
  return system === "imperial" ? fahrenheit : ((fahrenheit - 32) * 5) / 9;
}

function speedIn(system: UnitSystem, mph: number): number {
  return system === "imperial" ? mph : mph * KM_PER_MILE;
}

/** A temperature in whole degrees, °F or °C: "21°", or "-6°" in metric. */
export function temperature(fahrenheit: number, system: UnitSystem = UNIT_SYSTEM): string {
  return `${Math.round(degreesIn(system, fahrenheit))}°`;
}

/** A temperature range with the mark once: "19–23°", "-5 to 3°". */
export function temperatureRange(
  low: number,
  high: number,
  system: UnitSystem = UNIT_SYSTEM,
): string {
  return `${wholeRange(degreesIn(system, low), degreesIn(system, high))}°`;
}

/** The unit after a wind speed. */
export function speedUnit(system: UnitSystem = UNIT_SYSTEM): string {
  return system === "imperial" ? "mph" : "km/h";
}

/** A wind speed in whole mph, or km/h in metric: "32 mph", "51 km/h". */
export function speed(mph: number, system: UnitSystem = UNIT_SYSTEM): string {
  return `${Math.round(speedIn(system, mph))} ${speedUnit(system)}`;
}

/** The numbers of a wind range, for under a speed that has the unit: "26–38". */
export function speedRange(low: number, high: number, system: UnitSystem = UNIT_SYSTEM): string {
  return wholeRange(speedIn(system, low), speedIn(system, high));
}

/** The unit after an elevation. */
export function elevationUnit(system: UnitSystem = UNIT_SYSTEM): string {
  return system === "imperial" ? "ft" : "m";
}

/** An elevation in whole feet, or metres in metric: "11,018 ft", "3,358 m". */
export function elevation(feet: number, system: UnitSystem = UNIT_SYSTEM): string {
  // "+ 0" drops the minus of a height that rounds to -0.
  const value = Math.round(system === "imperial" ? feet : feetToMetres(feet)) + 0;
  return `${value.toLocaleString("en-US")} ${elevationUnit(system)}`;
}

/**
 * A distance in words: "4.2 miles", "31 miles", or "6.8 km" in metric. One decimal under 10, whole numbers
 * from there.
 */
export function distance(miles: number, system: UnitSystem = UNIT_SYSTEM): string {
  const value = system === "imperial" ? miles : miles * KM_PER_MILE;
  const number = value < 9.95 ? Number(value.toFixed(1)) : Math.round(value);
  if (system === "metric") return `${number} km`;
  return `${number} ${number === 1 ? "mile" : "miles"}`;
}

/** Unit words a screen reader should say for each written unit. */
const SPOKEN_UNITS: [RegExp, string, string][] = [
  [/″/g, " inch", " inches"],
  [/ cm\b/g, " centimetre", " centimetres"],
  [/ mm\b/g, " millimetre", " millimetres"],
  // Before " km", which it starts with.
  [/ km\/h/g, " kilometre an hour", " kilometres an hour"],
  [/ km\b/g, " kilometre", " kilometres"],
  [/ m\b/g, " metre", " metres"],
];

/** A number as Medi writes it: "0.5", "35", "3,358". */
const NUMBER = "\\d[\\d,]*(?:\\.\\d+)?";
/** Any written unit a screen reader would misread. */
const UNIT = "(?:″| (?:cm|mm|km/h|km|m)\\b)";
const RANGE = new RegExp(`(${NUMBER})–(?=${NUMBER}${UNIT})`, "g");
const LENGTH = new RegExp(`\\d${UNIT}`);

/**
 * The words a screen reader should say for text holding lengths: "9–15″ from Saturday" becomes
 * "9 to 15 inches from Saturday", "1″" becomes "1 inch". Metric elevations, distances and winds get
 * their words too: "3,358 m" becomes "3,358 metres". Feet, miles and mph stay as written, and text with
 * no length comes back unchanged.
 */
export function spokenLengths(text: string): string {
  let out = text.replace(RANGE, "$1 to ");
  for (const [mark, one, many] of SPOKEN_UNITS) {
    out = out.replace(new RegExp(`(${NUMBER})${mark.source}`, "g"), (_, n: string) =>
      Number(n) === 1 ? `${n}${one}` : `${n}${many}`,
    );
  }
  return out;
}

/** True when the text holds a length that a screen reader would misread, such as "35″" or "3,358 m". */
export function hasLength(text: string): boolean {
  return LENGTH.test(text);
}

/**
 * A written temperature, "21°" or "-7 to -5°", as a screen reader should hear it: "21°F", or in metric
 * "-7 to -5 degrees Celsius".
 */
export function spokenTemperature(text: string, system: UnitSystem = UNIT_SYSTEM): string {
  const range = text.replace("–", " to ");
  if (system === "imperial") return `${range}F`;
  return `${range.replace("°", "")} ${/^-?1°$/.test(text) ? "degree" : "degrees"} Celsius`;
}
