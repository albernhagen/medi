// The Light word (MEDI-661; docs/features/light.md): whether an hour or a day is Bluebird, Mixed
// sun, Flat light or Socked in. One set of functions and cut points serves the day cards and the
// strip in the hourly charts. No React and no clock, so each cut point is unit tested here. A missing
// value is never read as clear: with no cloud from any model there is no word.

import {
  mean,
  modelInfos,
  toModelSeries,
  type ApiConditions,
  type ApiForecast,
  type Value,
} from "./forecast";
import type { HourBlock } from "./hourly-charts";
import { isSnowyHour } from "./storm";
import { isRainyHour } from "./weather-row";

/** The four words, from the best light to the worst. */
export const LIGHTS = ["bluebird", "mixed-sun", "flat-light", "socked-in"] as const;
export type Light = (typeof LIGHTS)[number];

export const LIGHT_WORDS: Record<Light, string> = {
  bluebird: "Bluebird",
  "mixed-sun": "Mixed sun",
  "flat-light": "Flat light",
  "socked-in": "Socked in",
};

/** Socked in: low cloud of at least this many percent... */
export const SOCKED_LOW_CLOUD = 80;
/** ...with visibility under this many feet, 1 mile... */
export const SOCKED_VISIBILITY_FEET = 5280;
/** ...or humidity of at least this many percent. */
export const SOCKED_HUMIDITY = 95;
/** Flat light: total cloud of at least this many percent... */
export const FLAT_CLOUD = 70;
/** ...or middle plus low cloud of at least this many percent, the two added up. */
export const FLAT_MID_LOW_CLOUD = 60;
/** The share of the daytime hours that must be socked in, or have snow or rain, to name the day. */
export const DAY_SHARE = 0.5;
/** Bluebird: total cloud under this many percent, and no snow or rain. */
export const BLUEBIRD_CLOUD = 20;
/** The models are split when their daytime cloud differs by at least this many points. */
export const SPLIT_POINTS = 40;
/** Daytime, as local hours, on a date with no sunrise or sunset. */
export const DAY_FROM_HOUR = 6;
export const DAY_TO_HOUR = 18;

export interface DayLight {
  light: Light;
  /** Total cloud in whole percent, the mean across the models. */
  cloud: number;
  /** The highest and lowest model differ by SPLIT_POINTS or more. */
  split: boolean;
}

/** An hour's light: "night" outside daytime, null in daytime with no cloud data. */
export type HourLight = Light | "night" | null;

/** What the hourly charts draw: one value per forecast hour, and one per date for the text list. */
export interface ForecastLight {
  hours: HourLight[];
  days: { date: string; light: DayLight | null }[];
}

/** What the rule reads, one entry per forecast hour in each list. */
export interface LightValues {
  /** Total cloud in percent, a list per model that counts. */
  cloud: Value[][];
  /** Snow or rain is falling. */
  wet: boolean[];
  /** The point's own values: cloud and humidity in percent, visibility in feet. */
  low: Value[];
  mid: Value[];
  humidity: Value[];
  visibility: Value[];
}

/** The mean of `values` over the hours; null when any hour has none, so a gap never skews it. */
function meanOver(values: Value[], hours: number[]): Value {
  const present = hours.flatMap((i) => values[i] ?? []);
  return present.length === hours.length && hours.length > 0 ? mean(present) : null;
}

function isSockedHour(v: LightValues, i: number): boolean {
  const low = v.low[i] ?? null;
  const seen = v.visibility[i] ?? null;
  const humidity = v.humidity[i] ?? null;
  return (
    low !== null &&
    low >= SOCKED_LOW_CLOUD &&
    ((seen !== null && seen < SOCKED_VISIBILITY_FEET) ||
      (humidity !== null && humidity >= SOCKED_HUMIDITY))
  );
}

/**
 * The light over the given hours: a day's daytime hours, or one hour on its own. The first that fits,
 * in order: Socked in, Flat light, Bluebird, Mixed sun. A model counts only with a cloud value at
 * every hour; null when none has. The cloud is compared as the whole percent the page shows, so the
 * word and the number beside it never disagree. An hour whose own values are missing counts as not
 * socked in, and the middle plus low cloud test is skipped when either has a gap.
 */
export function lightOver(v: LightValues, hours: number[]): DayLight | null {
  const byModel = v.cloud.flatMap((model) => meanOver(model, hours) ?? []);
  if (byModel.length === 0) return null;
  const cloud = Math.round(mean(byModel));
  const enough = (test: (i: number) => boolean) =>
    hours.filter(test).length >= hours.length * DAY_SHARE;
  const isWet = (i: number) => v.wet[i] === true;
  const mid = meanOver(v.mid, hours);
  const low = meanOver(v.low, hours);

  let light: Light = "mixed-sun";
  if (enough((i) => isSockedHour(v, i))) light = "socked-in";
  else if (
    cloud >= FLAT_CLOUD ||
    enough(isWet) ||
    (mid !== null && low !== null && mid + low >= FLAT_MID_LOW_CLOUD)
  ) {
    light = "flat-light";
  } else if (cloud < BLUEBIRD_CLOUD && !hours.some(isWet)) light = "bluebird";
  return { light, cloud, split: Math.max(...byModel) - Math.min(...byModel) >= SPLIT_POINTS };
}

/** Whether each hour is daytime: from sunrise to sunset, else from 6 AM to 6 PM local. */
export function daytimeHours(
  times: string[],
  daily: Pick<ApiForecast["daily"], "dates" | "sunrise" | "sunset">,
): boolean[] {
  return times.map((time) => {
    const d = daily.dates.indexOf(time.slice(0, 10));
    const rise = Date.parse(daily.sunrise?.[d] ?? "");
    const set = Date.parse(daily.sunset?.[d] ?? "");
    if (!Number.isNaN(rise) && !Number.isNaN(set)) {
      const at = Date.parse(time);
      return at >= rise && at < set;
    }
    const hour = Number(time.slice(11, 13));
    return hour >= DAY_FROM_HOUR && hour < DAY_TO_HOUR;
  });
}

/**
 * The forecast's light, by hour and by date, from the models in consensus and the point's own values.
 * An hour is wet by the weather symbols' rule, a snowy or a rainy hour (storm.ts, weather-row.ts).
 */
export function forecastLight(forecast: ApiForecast): ForecastLight {
  const { times } = forecast.hourly;
  const counted = new Set(modelInfos(forecast).flatMap((m) => (m.inConsensus ? [m.id] : [])));
  const models = toModelSeries(forecast).filter((m) => m.inConsensus);
  const point = (key: Exclude<keyof ApiConditions, "weatherCode">) =>
    forecast.conditions?.[key] ?? [];
  const values: LightValues = {
    cloud: forecast.hourly.models.flatMap((m) =>
      counted.has(m.model) && m.cloudCover ? [m.cloudCover] : [],
    ),
    wet: times.map((_, i) => isSnowyHour(models, i) || isRainyHour(models, i)),
    low: point("cloudCoverLow"),
    mid: point("cloudCoverMid"),
    humidity: point("relativeHumidity"),
    visibility: point("visibility"),
  };
  const daytime = daytimeHours(times, forecast.daily);
  return {
    hours: times.map((_, i) => (daytime[i] ? (lightOver(values, [i])?.light ?? null) : "night")),
    days: forecast.daily.dates.map((date) => ({
      date,
      light: lightOver(
        values,
        times.flatMap((time, i) => (daytime[i] && time.startsWith(date) ? [i] : [])),
      ),
    })),
  };
}

/** The quiet detail after a day's word: ", 80% cloud", with ", models split" when they are. */
export function lightDetail({ cloud, split }: Pick<DayLight, "cloud" | "split">): string {
  return `, ${cloud}% cloud${split ? ", models split" : ""}`;
}

/** The day cards' longest Light lines, so every card keeps room for one (MEDI-620). */
export const LONGEST_DAY_LIGHT = LIGHTS.map(
  (light) => LIGHT_WORDS[light] + lightDetail({ cloud: 100, split: true }),
);

/** The light at the chosen time in words, "night" at night, or null for a dash. */
export function hourLightWord(light: HourLight | undefined): string | null {
  if (light === "night") return "night";
  return light ? LIGHT_WORDS[light] : null;
}

/** What the chosen time's light can say, so its line keeps one height (MEDI-620). */
export const LONGEST_HOUR_LIGHT = LIGHTS.map((light) => `Light: ${LIGHT_WORDS[light]}`);

export interface LightCell extends HourBlock {
  /** The most common light of the cell's daytime hours; "night" when it has none, null for no data. */
  light: HourLight;
}

/**
 * The strip's cells, one for each of the weather symbols' blocks. A cell takes the most common light
 * of its daytime hours, the worse one on a tie, and leaves out hours with no data.
 */
export function lightCells(blocks: HourBlock[], hours: HourLight[]): LightCell[] {
  return blocks.map(({ from, to }) => {
    const daytime = hours.slice(from, to).filter((h) => h !== "night");
    if (daytime.length === 0 && hours.length > from) return { from, to, light: "night" };
    let light: Light | null = null;
    let most = 0;
    for (const word of LIGHTS) {
      const count = daytime.filter((h) => h === word).length;
      if (count > 0 && count >= most) [light, most] = [word, count];
    }
    return { from, to, light };
  });
}
