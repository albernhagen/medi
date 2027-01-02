// The 14-day strip (MEDI-298; docs/product/redesign.md, Forecast page, item 5): one card per day
// with the snow range, sky, high and low, peak gust and how many models reach the day. Pure rules
// only: no React and no clock. The page passes `now` to find today.

import {
  length,
  lengthRange,
  measureFrom,
  measureIn,
  UNIT_SYSTEM,
  type UnitSystem,
} from "../../lib/units";
import { forecastLight, type DayLight } from "./light";
import { NO_SNOW_BELOW, snowType, type SnowType } from "./snow-math";
import {
  dayName,
  mean,
  median,
  modelInfos,
  spread,
  toModelSeries,
  waterOver,
  type ApiForecast,
  type Spread,
  type Value,
} from "./forecast";

/** Days the strip shows at most. */
export const STRIP_DAYS = 14;
/**
 * The snow bars' shared scale, in inches or centimetres: the lowest its top goes, so a small week doesn't
 * look big, and the steps it goes up in.
 */
const BAR_SCALE: Record<UnitSystem, { least: number; step: number }> = {
  imperial: { least: 10, step: 5 },
  metric: { least: 25, step: 5 },
};
/** Hours of one kind of precipitation that make it the day's sky word. */
export const WET_HOURS = 3;

export type SkyWord = "Sunny" | "Partly cloudy" | "Cloudy" | "Snow" | "Rain";

export interface DayCard {
  date: string;
  /** "Fri". */
  weekday: string;
  /** "Feb 20". */
  dateText: string;
  /** "Friday, February 20", for the button's name. */
  dayWords: string;
  /** Lowest to highest of the models that fully cover the day. */
  snow: Spread;
  /** "5–9″", "0.4–2″", "6″" or "No snow". */
  snowText: string;
  /** The range's ends on the scale all the days share, in percent of the bar; null for "No snow". */
  bar: { low: number; high: number } | null;
  /**
   * What kind of snow it is in one word, and its numbers (MEDI-426); null for too little snow and no
   * rain.
   */
  type: SnowType | null;
  sky: SkyWord | null;
  /** Whether the day has sun or flat light (MEDI-661, light.ts); null when no model has cloud data. */
  light: DayLight | null;
  /** Middle of the covering models' highs and lows, °F, and of their peak gusts, mph. */
  highF: Value;
  lowF: Value;
  gustMph: Value;
  /** How many models fully cover the day, of how many in consensus. */
  models: number;
  of: number;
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

/** One WMO weather code as a sky word; null for a code Medi doesn't know. */
export function skyOf(code: number): SkyWord | null {
  if (code === 0 || code === 1) return "Sunny";
  if (code === 2) return "Partly cloudy";
  if (code === 3 || code === 45 || code === 48) return "Cloudy";
  if ((code >= 71 && code <= 77) || code === 85 || code === 86) return "Snow";
  if ((code >= 51 && code <= 67) || (code >= 80 && code <= 82) || code >= 95) return "Rain";
  return null;
}

/**
 * The day's sky word from its hours' weather codes. Snow or rain when that falls in at least 3 of
 * the day's hours (snow wins a tie). Otherwise the sky seen most in the daytime hours, from 6 AM to
 * 6 PM, or in every hour when there are none; a tie goes to the cloudier word. Null with no code.
 */
export function daySky(hours: { time: string; code: Value }[]): SkyWord | null {
  const words = hours.map((h) => ({
    hour: Number(h.time.slice(11, 13)),
    word: h.code === null ? null : skyOf(h.code),
  }));
  const snow = words.filter((w) => w.word === "Snow").length;
  const rain = words.filter((w) => w.word === "Rain").length;
  if (Math.max(snow, rain) >= WET_HOURS) return snow >= rain ? "Snow" : "Rain";
  // A wet hour too short to name the day still counts as a cloudy one.
  const dry = words.flatMap((w) =>
    w.word === null
      ? []
      : [{ hour: w.hour, word: w.word === "Snow" || w.word === "Rain" ? "Cloudy" : w.word }],
  );
  const day = dry.filter((w) => w.hour >= 6 && w.hour < 18);
  const pool = day.length > 0 ? day : dry;
  if (pool.length === 0) return null;
  const order: SkyWord[] = ["Cloudy", "Partly cloudy", "Sunny"];
  const counts = order.map((word) => pool.filter((w) => w.word === word).length);
  return order[counts.indexOf(Math.max(...counts))]!;
}

/**
 * "5–9″", "6″" when both ends round alike, or "No snow" when the highest is under 0.3″. One
 * decimal under 1 inch, whole inches from there; a trace is "0".
 */
export function snowRangeText(snow: Spread, units: UnitSystem = UNIT_SYSTEM): string {
  if (snow.high < NO_SNOW_BELOW) return "No snow";
  return lengthRange(snow.low, snow.high, { system: units });
}

/**
 * The scale's top, as inches: the largest high end of the days, rounded up to 5 in and at least 10 in, or
 * to 5 cm and at least 25 cm.
 */
export function barTop(snows: Spread[], units: UnitSystem = UNIT_SYSTEM): number {
  const { least, step } = BAR_SCALE[units];
  const most = Math.max(least, ...snows.map((s) => measureIn("snow", s.high, units)));
  return measureFrom("snow", Math.ceil(most / step) * step, units);
}

/** The range's ends as percent of a bar from 0 to `top` inches; null for "No snow". */
export function snowBar(snow: Spread, top: number): { low: number; high: number } | null {
  if (snow.high < NO_SNOW_BELOW) return null;
  const at = (v: number) => (Math.max(v, 0) / top) * 100;
  return { low: at(snow.low), high: at(snow.high) };
}

/** What "How to read this" says about the bars, with the scale's top. */
export function barNote(top: number, units: UnitSystem = UNIT_SYSTEM): string {
  return `The bar is that day’s snow: solid to the lowest model, lighter to the highest, and every day is on the same scale, 0 to ${length(top, { system: units })}.`;
}

function middleOf(values: Value[]): Value {
  const present = values.filter((v): v is number => v !== null);
  return present.length ? median(present) : null;
}

/**
 * One card per day, up to 14 from the first date, for each day at least one model in consensus
 * fully covers: a model whose day is partial, or has no snow value, is left out of that day's range,
 * values and count. A day no model covers has no card.
 */
export function toDayCards(forecast: ApiForecast, units: UnitSystem = UNIT_SYSTEM): DayCard[] {
  const consensus = modelInfos(forecast).filter((m) => m.inConsensus);
  const daily = consensus.flatMap((m) => {
    const data = forecast.daily.models.find((d) => d.model === m.id);
    return data ? [data] : [];
  });
  const { times } = forecast.hourly;
  const series = new Map(toModelSeries(forecast).map((m) => [m.id, m]));
  const codes = forecast.conditions?.weatherCode;
  const light = forecastLight(forecast).days;
  const days = forecast.daily.dates.slice(0, STRIP_DAYS);
  const cards = days.flatMap((date, d): Omit<DayCard, "bar">[] => {
    const covering = daily.filter(
      (m) => m.partial[d] === false && typeof m.snowfall[d] === "number",
    );
    if (covering.length === 0) return [];
    const snow = spread(
      covering.map((m) => m.snowfall[d] ?? null),
      mean,
    )!;
    const pick = (field: "high" | "low" | "maxWindGust") =>
      middleOf(covering.map((m) => m[field]?.[d] ?? null));
    const hours = times.flatMap((time, i) => (time.startsWith(date) ? [i] : []));
    const waterOf = (id: string, kind: "snowWater" | "rainWater") => {
      const model = series.get(id);
      return model ? waterOver(model, hours, kind) : null;
    };
    const name = dayName(date);
    const month = MONTHS[Number(date.slice(5, 7)) - 1] ?? "";
    const day = Number(date.slice(8, 10));
    return [
      {
        date,
        weekday: name.slice(0, 3),
        dateText: `${month.slice(0, 3)} ${day}`,
        dayWords: `${name}, ${month} ${day}`,
        snow,
        snowText: snowRangeText(snow, units),
        type: snowType(
          covering.map((m) => ({
            snow: m.snowfall[d]!,
            snowWater: waterOf(m.model, "snowWater"),
            rainWater: waterOf(m.model, "rainWater"),
          })),
          units,
        ),
        sky: daySky(codes ? hours.map((i) => ({ time: times[i]!, code: codes[i] ?? null })) : []),
        light: light[d]!.light,
        highF: pick("high"),
        lowF: pick("low"),
        gustMph: pick("maxWindGust"),
        models: covering.length,
        of: consensus.length,
      },
    ];
  });
  const top = barTop(
    cards.map((card) => card.snow),
    units,
  );
  return cards.map((card) => ({ ...card, bar: snowBar(card.snow, top) }));
}

/** "2026-02-19T06:58:00-07:00" reads "6:58 AM": the local time as sent, in the point's zone. */
export function clockTime(time: string): string {
  const hour = Number(time.slice(11, 13));
  return `${hour % 12 === 0 ? 12 : hour % 12}:${time.slice(14, 16)} ${hour < 12 ? "AM" : "PM"}`;
}

/** The date `now` falls on in the zone (one the runtime knows), such as "2026-02-19". */
export function localDate(now: Date, zone: string): string {
  // en-CA writes dates as YYYY-MM-DD.
  return new Intl.DateTimeFormat("en-CA", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    timeZone: zone,
  }).format(now);
}

/** What "How to read this" says about the days: why the range narrows in later ones. */
export const STRIP_NOTE =
  "Later days have fewer models, so their range narrows because models drop out, not because they agree.";

/**
 * Today's sunrise and sunset in one sentence, or null when the API didn't send both for today.
 * `zone` is the point's, already checked by the caller.
 */
export function sunTimes(forecast: ApiForecast, now: Date, zone: string): string | null {
  const today = forecast.daily.dates.indexOf(localDate(now, zone));
  const rise = today < 0 ? null : (forecast.daily.sunrise?.[today] ?? null);
  const set = today < 0 ? null : (forecast.daily.sunset?.[today] ?? null);
  if (!rise || !set) return null;
  return `Today the sun rises at ${clockTime(rise)} and sets at ${clockTime(set)}.`;
}
