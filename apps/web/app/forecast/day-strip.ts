// The 14-day strip (MEDI-298; docs/product/redesign.md, Forecast page, item 5): one card per day
// with the snow range, sky, high and low, peak gust and how many models reach the day. Pure rules
// only: no React and no clock. The page passes `now` to find today.

import { lengthRange } from "../../lib/units";
import { isPastSkill, spanRange } from "./long-range";
import { chanceText, type ChanceDay } from "./probabilities";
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
/** The snow bar's fixed scale: 0 to this many inches, so days compare at a glance. */
export const BAR_TOP_INCHES = 10;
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
  /**
   * Day 8 or later (MEDI-342): the card shows the ensembles' chance and range in place of the
   * models' snow, so `snow` is null, `snowText` empty and `bar` null.
   */
  longRange: boolean;
  /** Lowest to highest of the models that fully cover the day; null on a long-range day. */
  snow: Spread | null;
  /** "5–9″", "0.4–2″", "6″" or "No snow"; empty on a long-range day. */
  snowText: string;
  /** The range on the 0 to 10 in scale, in percent of the bar; null for "No snow". */
  bar: { from: number; to: number } | null;
  /**
   * What kind of snow it is in one word, and its numbers (MEDI-426); null for too little snow and no
   * rain, and on a long-range day, which has no single snow total to explain.
   */
  type: SnowType | null;
  sky: SkyWord | null;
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
export function snowRangeText(snow: Spread): string {
  if (snow.high < NO_SNOW_BELOW) return "No snow";
  return lengthRange(snow.low, snow.high);
}

/** The range as percent of the 0 to 10 in bar, capped at its end; null for "No snow". */
export function snowBar(
  snow: Spread | { low: number; high: number },
): { from: number; to: number } | null {
  if (snow.high < NO_SNOW_BELOW) return null;
  const at = (v: number) => (Math.min(Math.max(v, 0), BAR_TOP_INCHES) / BAR_TOP_INCHES) * 100;
  return { from: at(snow.low), to: at(snow.high) };
}

function middleOf(values: Value[]): Value {
  const present = values.filter((v): v is number => v !== null);
  return present.length ? median(present) : null;
}

/**
 * One card per day, up to 14 from the first date, for each day at least one model in consensus
 * fully covers: a model whose day is partial, or has no snow value, is left out of that day's range,
 * values and count. A day no model covers has no card. With `today` (the point's local date, day 1),
 * days 8 to 14 are long-range cards with no model snow (MEDI-342): they have a card even when no
 * model covers them, since their snow comes from the ensembles.
 */
export function toDayCards(forecast: ApiForecast, today: string | null = null): DayCard[] {
  const consensus = modelInfos(forecast).filter((m) => m.inConsensus);
  const daily = consensus.flatMap((m) => {
    const data = forecast.daily.models.find((d) => d.model === m.id);
    return data ? [data] : [];
  });
  const { times } = forecast.hourly;
  const series = new Map(toModelSeries(forecast).map((m) => [m.id, m]));
  const codes = forecast.conditions?.weatherCode;
  return forecast.daily.dates.slice(0, STRIP_DAYS).flatMap((date, d): DayCard[] => {
    const covering = daily.filter(
      (m) => m.partial[d] === false && typeof m.snowfall[d] === "number",
    );
    const longRange = today !== null && isPastSkill(date, today);
    if (covering.length === 0 && !longRange) return [];
    const snow = longRange
      ? null
      : spread(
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
        longRange,
        snow,
        snowText: snow ? snowRangeText(snow) : "",
        bar: snow ? snowBar(snow) : null,
        type: longRange
          ? null
          : snowType(
              covering.map((m) => ({
                snow: m.snowfall[d]!,
                snowWater: waterOf(m.model, "snowWater"),
                rainWater: waterOf(m.model, "rainWater"),
              })),
            ),
        sky: daySky(codes ? hours.map((i) => ({ time: times[i]!, code: codes[i] ?? null })) : []),
        highF: pick("high"),
        lowF: pick("low"),
        gustMph: pick("maxWindGust"),
        models: covering.length,
        of: consensus.length,
      },
    ];
  });
}

/** A day past day 7 on the 14-day strip: the ensembles' chance and range, or why there is none. */
export type LongRangeSnow =
  | { status: "loading" }
  | { status: "unavailable" }
  | {
      status: "ready";
      /**
       * The 10th to 90th percentile of the runs' day totals, never one number: "0.5–6″", or
       * "No snow" when the 90th is under 0.3″.
       */
      range: string;
      /** The range on the 0 to 10″ bar, in percent; null for "No snow". */
      bar: { from: number; to: number } | null;
      /** "40%", "<1%". */
      chance: string;
    };

/**
 * One late day from the ensembles all together. Unavailable when the ensembles have no full day
 * for it, or no chance of 1″ or more: never a fallback to a model total.
 */
export function longRangeSnow(day: ChanceDay | undefined): LongRangeSnow {
  const chance = day?.chances[0] ?? null;
  const snowfall = day?.snowfall ?? null;
  if (!day || chance === null || snowfall === null) return { status: "unavailable" };
  return {
    status: "ready",
    range: snowfall.high < NO_SNOW_BELOW ? "No snow" : spanRange(snowfall.low, snowfall.high),
    bar: snowBar(snowfall),
    chance: chanceText(chance)!,
  };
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

/**
 * The sentence under the heading: why the range narrows in later days, and today's sunrise and
 * sunset when the API sent them for today. `zone` is the point's, already checked by the caller.
 */
export function stripNote(forecast: ApiForecast, now: Date, zone: string): string {
  const lead =
    "Later days have fewer models, so their range narrows because models drop out, not because they agree";
  const today = forecast.daily.dates.indexOf(localDate(now, zone));
  const rise = today < 0 ? null : (forecast.daily.sunrise?.[today] ?? null);
  const set = today < 0 ? null : (forecast.daily.sunset?.[today] ?? null);
  if (rise && set) {
    return `${lead}; today the sun rises at ${clockTime(rise)} and sets at ${clockTime(set)}.`;
  }
  return `${lead}.`;
}

/**
 * The count under a day card. On days 1 to 7 it counts the models behind the whole card. Past day 7
 * the snow comes from the ensembles, so the count names what the models still give: sky,
 * temperature and gusts. With no model reaching the day it says so, never "0 of N models" beside
 * an ensemble range.
 */
export function modelCountText(card: Pick<DayCard, "models" | "of" | "longRange">): string {
  if (!card.longRange) return `${card.models} of ${card.of} models`;
  if (card.models === 0) return "No model reaches this day";
  return `Sky, temps, gusts: ${card.models} of ${card.of} models`;
}
