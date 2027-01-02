// Domain for Overview's "Right now" readings (MEDI-299, MEDI-707, docs/features/right-now.md): what
// the weather is doing at the current hour, and what the nearest SNOTEL station measures. Pure
// functions only: no React, no fetch, no clock.

import {
  fullTemperature,
  length,
  speed,
  temperature,
  UNIT_SYSTEM,
  type UnitSystem,
} from "../../lib/units";
import { toHourly, type ApiForecast, type Value } from "./forecast";
import { visibilityText } from "./hourly-charts";
import type { NearbyStation, NearbyStationsResult } from "./nearby";

// --- The nearest station's latest reading, from the page's one GET /snow/stations answer ---

/** The nearest station and its newest day's readings; a value the station didn't send is null. */
export type ApiStationReading = Pick<
  NearbyStation,
  "date" | "readingAt" | "depthInches" | "newSnow24hInches"
>;

/** `station` is null when none is in range; not `ok` when the stations didn't load. */
export type StationReadingResult = { ok: true; station: ApiStationReading | null } | { ok: false };

/**
 * The nearest SNOTEL station of those the page asked for (nearby.ts), nearest first. A British
 * Columbia station is passed over: its licence asks for a credit the reading has no room for.
 */
export function nearestReading(result: NearbyStationsResult): StationReadingResult {
  if (!result.ok) return { ok: false };
  return { ok: true, station: result.stations.find((s) => s.network === "SNOTEL") ?? null };
}

// --- The readings ---

/** What the forecast says for the current hour; a missing value is null. */
export interface Conditions {
  temperatureF: Value;
  feelsLikeF: Value;
  windMph: Value;
  /** Degrees the wind blows from. */
  windFrom: Value;
  gustMph: Value;
  /** A WMO weather code. */
  code: Value;
  visibilityFeet: Value;
}

const COMPASS = [
  "north",
  "northeast",
  "east",
  "southeast",
  "south",
  "southwest",
  "west",
  "northwest",
];

/** "southwest" for 225°: the eight points, each 45° wide. */
export function compassWord(degrees: number): string {
  const index = Math.round((((degrees % 360) + 360) % 360) / 45) % 8;
  return COMPASS[index]!;
}

/** One WMO weather code in words; null for a code Medi doesn't know. */
export function skyNow(code: number): string | null {
  if (code === 0) return "Clear";
  if (code === 1) return "Mostly clear";
  if (code === 2) return "Partly cloudy";
  if (code === 3) return "Cloudy";
  if (code === 45 || code === 48) return "Foggy";
  if (code === 56 || code === 57 || code === 66 || code === 67) return "Freezing rain";
  if (code >= 51 && code <= 55) return "Drizzle";
  if (code >= 61 && code <= 65) return "Rain";
  if (code === 80 || code === 81 || code === 82) return "Rain showers";
  if (code === 85 || code === 86) return "Snow showers";
  if (code >= 71 && code <= 77) return "Snow";
  if (code >= 95 && code <= 99) return "Thunderstorms";
  return null;
}

/** An hour is the current one for this long, in milliseconds. */
const HOUR_MS = 3_600_000;

/**
 * The index of the hour `now` falls in: the last hour that has started. Null when the forecast's
 * hours end before `now` or start after it, so a stale answer never shows as current.
 */
export function currentHour(times: string[], now: Date): number | null {
  const at = now.getTime();
  let found: number | null = null;
  for (const [i, time] of times.entries()) {
    const start = Date.parse(time);
    if (Number.isNaN(start)) continue;
    if (start <= at && at < start + HOUR_MS) found = i;
  }
  return found;
}

/**
 * The current hour's values: temperature, wind and gusts are the middle of the models in
 * consensus; feels-like and the weather code come from the point's own series. Null when the
 * forecast has no hour for now.
 */
export function conditionsNow(forecast: ApiForecast, now: Date): Conditions | null {
  const i = currentHour(forecast.hourly.times, now);
  if (i === null) return null;
  const hourly = toHourly(forecast);
  return {
    temperatureF: hourly.temperature[i]?.middle ?? null,
    feelsLikeF: forecast.conditions?.apparentTemperature?.[i] ?? null,
    windMph: hourly.wind[i] ?? null,
    windFrom: hourly.direction[i] ?? null,
    gustMph: hourly.gust[i] ?? null,
    code: forecast.conditions?.weatherCode[i] ?? null,
    visibilityFeet: hourly.visibility[i] ?? null,
  };
}

/** One of the "Right now" readings: a quiet label, the value in large type and one quiet line. */
export interface Reading {
  label: string;
  value: string;
  note: string | null;
}

function noteOf(parts: (string | null)[]): string | null {
  const text = parts.filter((part) => part !== null).join(", ");
  return text ? text.charAt(0).toUpperCase() + text.slice(1) : null;
}

/** The temperature, wind and sky readings. A reading with no value is left out, never a dash. */
export function weatherReadings(c: Conditions, units: UnitSystem = UNIT_SYSTEM): Reading[] {
  const readings: Reading[] = [];
  const feels = c.feelsLikeF === null ? null : temperature(c.feelsLikeF, units);
  if (c.temperatureF !== null) {
    const value = fullTemperature(c.temperatureF, units);
    readings.push({ label: "Temperature", value, note: feels && `Feels like ${feels}` });
  } else if (c.feelsLikeF !== null) {
    readings.push({ label: "Feels like", value: fullTemperature(c.feelsLikeF, units), note: null });
  }
  const gust = c.gustMph === null ? null : speed(c.gustMph, units);
  if (c.windMph !== null) {
    const from =
      c.windFrom !== null && Math.round(c.windMph) > 0
        ? `from the ${compassWord(c.windFrom)}`
        : null;
    readings.push({
      label: "Wind",
      value: speed(c.windMph, units),
      note: noteOf([from, gust && `gusts ${gust}`]),
    });
  } else if (gust) {
    readings.push({ label: "Gusts", value: gust, note: null });
  }
  const sky = c.code === null ? null : skyNow(c.code);
  if (sky) {
    const seen = visibilityText(c.visibilityFeet, units);
    readings.push({ label: "Sky", value: sky, note: seen && `Visibility ${seen}` });
  }
  return readings;
}

/** The weather's readings for the current hour: none when the forecast has no hour for now. */
export function rightNowReadings(
  forecast: ApiForecast,
  now: Date,
  units: UnitSystem = UNIT_SYSTEM,
): Reading[] {
  const c = conditionsNow(forecast, now);
  return c ? weatherReadings(c, units) : [];
}

/** The calendar day at the point, such as "2026-12-28". */
export function dayAt(now: Date, timeZone: string): string {
  return new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(now);
}

/** True when `date` is today or yesterday on the calendar at the point. */
export function isCurrentReading(date: string, now: Date, timeZone: string): boolean {
  const days =
    (Date.parse(`${dayAt(now, timeZone)}T00:00:00Z`) - Date.parse(`${date}T00:00:00Z`)) /
    86_400_000;
  return days === 0 || days === 1;
}

/**
 * The snow reading: the nearest station's depth, with its new snow in 24 hours and the season's
 * percent of normal under it. With no depth, the new snow is the reading. Null when the station sent
 * neither, or when its reading is not from today or yesterday at the point: the API keeps a station
 * up to 3 days behind, and an old reading isn't "right now". Yesterday counts because a station's
 * daily reading is the newest there is until the next one. The percent is of the snow's water, not
 * its depth, so it says "snowpack".
 */
export function snowReading(
  station: ApiStationReading,
  percentOfNormal: number | null,
  now: Date,
  timeZone: string,
  units: UnitSystem = UNIT_SYSTEM,
): Reading | null {
  if (!isCurrentReading(station.date, now, timeZone)) return null;
  const whole = (inches: number | null) =>
    inches === null ? null : length(inches, { system: units, rounding: "whole" });
  const depth = whole(station.depthInches);
  const added = whole(station.newSnow24hInches);
  const normal = percentOfNormal === null ? null : `snowpack ${percentOfNormal}% of normal`;
  if (depth !== null) {
    const fresh = added && `${added} new in 24 hours`;
    return { label: "Snow on the ground", value: depth, note: noteOf([fresh, normal]) };
  }
  if (added === null) return null;
  return { label: "New snow in 24 hours", value: added, note: noteOf([normal]) };
}
