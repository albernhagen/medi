// Domain for the forecast page's "Right now" line (MEDI-299, docs/features/right-now.md): what the
// weather is doing at the current hour, and what the nearest SNOTEL station measures. Pure
// functions only: no React, no fetch, no clock.

import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import { length } from "../../lib/units";
import { toHourly, type ApiForecast, type ForecastState, type Value } from "./forecast";
import { asksSnowDepth, stationName } from "./measured-depth";

// --- The nearest station's latest reading (GET /snow/stations) ---

/** The nearest station and its newest day's readings; a value the station didn't send is null. */
export interface ApiStationReading {
  name: string;
  /** The station's day the readings are from, such as "2026-12-28". */
  date: string;
  /** Inches of snow on the ground. */
  depthInches: number | null;
  /** The rise in depth over 24 hours, in inches, never below 0. */
  newSnow24hInches: number | null;
}

/** "unavailable": the call failed or its answer was unreadable. */
export type StationReadingResult = { ok: true; station: ApiStationReading | null } | { ok: false };

/** Port: where the nearest station's reading comes from. lib/medi-api-client.ts is the adapter. */
export interface SnowStationsSource {
  getStationReading(coordinates: Coordinates): Promise<StationReadingResult>;
}

/** The reading for the typed point, or null when the page has no line for it (not a US point). */
export async function lookUpStationReading(
  state: ForecastState,
  source: SnowStationsSource,
): Promise<StationReadingResult | null> {
  if (!asksSnowDepth(state)) return null;
  const parsed = parseCoordinates(state.input);
  if (!parsed.ok) return null;
  return source.getStationReading(parsed.coordinates);
}

// --- The line ---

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
  };
}

const degrees = (value: number) => `${Math.round(value)}°`;

/**
 * The weather sentences, each dropped when its values are missing: "Right now: 19°F, feels like 8°.
 * Wind 12 mph from the southwest, gusts 24. Mostly cloudy." Null when nothing is known.
 */
export function weatherSentences(c: Conditions): string[] {
  const sentences: string[] = [];
  const temperature: string[] = [];
  if (c.temperatureF !== null) temperature.push(`${degrees(c.temperatureF)}F`);
  if (c.feelsLikeF !== null) temperature.push(`feels like ${degrees(c.feelsLikeF)}`);
  if (temperature.length > 0) {
    const text = temperature.join(", ");
    sentences.push(text.charAt(0).toUpperCase() + text.slice(1));
  }
  const wind = c.windMph === null ? null : Math.round(c.windMph);
  const gust = c.gustMph === null ? null : Math.round(c.gustMph);
  if (wind !== null) {
    const from = c.windFrom !== null && wind > 0 ? ` from the ${compassWord(c.windFrom)}` : "";
    sentences.push(`Wind ${wind} mph${from}${gust !== null ? `, gusts ${gust}` : ""}`);
  } else if (gust !== null) {
    sentences.push(`Gusts ${gust} mph`);
  }
  const sky = c.code === null ? null : skyNow(c.code);
  if (sky) sentences.push(sky);
  return sentences;
}

/** The weather part of the line, or null when no value is known for the current hour. */
export function rightNowText(forecast: ApiForecast, now: Date): string | null {
  const c = conditionsNow(forecast, now);
  if (!c) return null;
  const sentences = weatherSentences(c);
  if (sentences.length === 0) return null;
  return `Right now: ${sentences.join(". ")}.`;
}

/** True when `date` is today or yesterday on the calendar at the point. */
export function isCurrentReading(date: string, now: Date, timeZone: string): boolean {
  const today = new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(now);
  const days = (Date.parse(`${today}T00:00:00Z`) - Date.parse(`${date}T00:00:00Z`)) / 86_400_000;
  return days === 0 || days === 1;
}

/**
 * The station sentence: "43″ on the ground at Red Mountain Pass SNOTEL, 1″ new in 24 hours."
 * Null when the station sent neither value, or when the reading is not from today or yesterday at
 * the point: the API keeps a station up to 3 days behind, and an old reading isn't "right now".
 * Yesterday counts because a station's daily reading is the newest there is until the next one.
 */
export function stationSentence(
  station: ApiStationReading,
  now: Date,
  timeZone: string,
): string | null {
  if (!isCurrentReading(station.date, now, timeZone)) return null;
  const name = stationName(station.name);
  const whole = (inches: number | null) =>
    inches === null ? null : length(inches, { rounding: "whole" });
  const depth = whole(station.depthInches);
  const added = whole(station.newSnow24hInches);
  if (depth !== null) {
    return `${depth} on the ground at ${name}${added !== null ? `, ${added} new in 24 hours` : ""}.`;
  }
  if (added !== null) return `${added} new in 24 hours at ${name}.`;
  return null;
}
