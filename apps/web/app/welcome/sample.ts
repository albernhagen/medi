// The invented data on the marketing page (/welcome) and the reading at an hour of its chart. Every
// place and number here is made up: no real area, avalanche center or forecast. No React and no
// network, so it is all unit tested (docs/features/welcome-page.md has the content rules).
import { dangerLabel, type DangerRow } from "../forecast/avalanche-forecast";
import type { ModelKey } from "../forecast/forecast";
import { clockWords } from "../forecast/stake";
import { length, lengthRange } from "../../lib/units";

/** The chart runs seven days from Thursday midnight, one step every 6 hours. */
export const DAYS = [
  "Thursday",
  "Friday",
  "Saturday",
  "Sunday",
  "Monday",
  "Tuesday",
  "Wednesday",
] as const;
export const STEP_HOURS = 6;
export const STEPS_PER_DAY = 24 / STEP_HOURS;
export const STEPS = DAYS.length * STEPS_PER_DAY;

/** Top of the chart's scale, in inches. */
export const SNOW_TOP = 25;

/** Where the stake starts: Tuesday 6 AM, late in the second storm. */
export const START_STEP = 5 * STEPS_PER_DAY + 1;

export interface SampleModel {
  key: ModelKey;
  name: string;
  /** Snow so far in inches, one value per step. */
  totals: number[];
}

/**
 * A model's running total from its two storms: dry until Friday 6 PM, the first storm to Saturday
 * 6 PM, dry until Monday 6 AM, the second storm to Tuesday 6 PM, then dry.
 */
function runningTotal(first: number[], second: number[]): number[] {
  const dry = (steps: number, total: number) => Array<number>(steps).fill(total);
  return [...dry(7, 0), ...first, ...dry(5, first.at(-1)!), ...second, ...dry(4, second.at(-1)!)];
}

export const SAMPLE_MODELS: readonly SampleModel[] = [
  {
    key: "nbm",
    name: "NBM",
    totals: runningTotal([0.4, 2, 3.6, 4.6, 5], [5.5, 7.5, 10, 12.5, 14, 14.7, 15]),
  },
  {
    key: "ecmwf",
    name: "ECMWF",
    totals: runningTotal([0.6, 2.8, 5, 6.4, 7], [7.8, 10.4, 13.6, 16.2, 18, 18.8, 19]),
  },
  {
    key: "gem",
    name: "GEM",
    totals: runningTotal([0.2, 1.4, 2.8, 3.7, 4], [4.4, 5.8, 7.8, 9.6, 11, 11.8, 12]),
  },
  {
    key: "gfs",
    name: "GFS",
    totals: runningTotal([0.9, 3.6, 6, 7.5, 8], [9.2, 12.6, 16.4, 19.8, 22, 22, 22]),
  },
  {
    key: "icon",
    name: "ICON",
    totals: runningTotal([0.5, 2.2, 4.2, 5.5, 6], [6.6, 8.8, 11.8, 14.2, 16, 16.8, 17]),
  },
  {
    key: "aifs",
    name: "AIFS",
    totals: runningTotal([0.3, 1.6, 3.4, 4.6, 5], [5.4, 7, 9.2, 11.4, 13, 13.3, 13.5]),
  },
];

/** The lowest and highest model at a step, in inches. */
export function spreadAt(step: number): { low: number; high: number } {
  const totals = SAMPLE_MODELS.map((m) => m.totals[step]!);
  return { low: Math.min(...totals), high: Math.max(...totals) };
}

export interface SampleReading {
  /** "Tue 6 AM", and "Tuesday, 6 AM" for screen readers. */
  hour: string;
  hourWords: string;
  /** The lowest to the highest model: "11–22″". */
  range: string;
  models: { key: ModelKey; name: string; value: number; text: string }[];
}

/** What the page says for one step of the chart: the hour, the range and every model's total. */
export function readingAt(step: number): SampleReading {
  const day = DAYS[Math.floor(step / STEPS_PER_DAY)]!;
  const clock = clockWords((step % STEPS_PER_DAY) * STEP_HOURS);
  const { low, high } = spreadAt(step);
  return {
    hour: `${day.slice(0, 3)} ${clock}`,
    hourWords: `${day}, ${clock}`,
    range: lengthRange(low, high),
    models: SAMPLE_MODELS.map(({ key, name, totals }) => ({
      key,
      name,
      value: totals[step]!,
      text: length(totals[step]!),
    })),
  };
}

const band = (id: DangerRow["band"], bandName: string, level: number): DangerRow => ({
  band: id,
  bandName,
  level,
  state: "rated",
  label: dangerLabel(level),
});

/** Larkspur Pass today, top band first. */
export const SAMPLE_DANGER: DangerRow[] = [
  band("upper", "Above treeline", 3),
  band("middle", "Near treeline", 2),
  band("lower", "Below treeline", 1),
];

export interface SampleArea {
  name: string;
  elevation: string;
  /** Today's highest danger, 1 to 5. */
  danger: number;
  /** Seven days of snow, lowest to highest model, in inches. */
  snow: [low: number, high: number];
  freezingLevel: string;
  snowpack: string;
  /** The daily email gives a quiet area a line, not a block. */
  quiet: boolean;
}

export const SAMPLE_AREAS: readonly SampleArea[] = [
  {
    name: "Larkspur Pass",
    elevation: "11,200 ft",
    danger: 3,
    snow: [12, 22],
    freezingLevel: "6,900 to 8,400 ft",
    snowpack: "112%",
    quiet: false,
  },
  {
    name: "Cinder Bowl",
    elevation: "9,850 ft",
    danger: 2,
    snow: [8, 15],
    freezingLevel: "7,300 to 8,800 ft",
    snowpack: "97%",
    quiet: false,
  },
  {
    name: "North Fork",
    elevation: "7,400 ft",
    danger: 2,
    snow: [5, 11],
    freezingLevel: "6,100 to 7,000 ft",
    snowpack: "104%",
    quiet: false,
  },
  {
    name: "Teller Creek",
    elevation: "10,300 ft",
    danger: 1,
    snow: [1, 3],
    freezingLevel: "8,200 to 9,600 ft",
    snowpack: "88%",
    quiet: true,
  },
];
