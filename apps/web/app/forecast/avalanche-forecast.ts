// Domain for the avalanche part of the forecast page (MEDI-102): the API's GET /avalanche/forecast
// answer (docs/features/avalanche-forecast.md), when to show it and what the page shows from it.
// Pure functions only: no React, no fetch, no clock. The API decides expiry against its own clock.

import { parseCoordinates, type Coordinates, type LookupInput } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import { knownZone } from "./time-text";
import type { ForecastState } from "./forecast";

/** Where to look when Medi couldn't get the avalanche forecast. */
export const AVALANCHE_ORG_URL = "https://avalanche.org/";
/** Avalanche Canada, Medi's source for Canadian forecasts. */
export const AVALANCHE_CANADA_URL = "https://avalanche.ca/";

/**
 * Centers with a field reports or observations page Medi knows of, by the API's center id. Other
 * centers get a link to their own site. avalanche.org's API for reports needs an approved origin; what was
 * reported to CAIC shows in "Recent reports nearby", to its readers only (MEDI-693).
 */
export const OBSERVATION_PAGES: Readonly<Record<string, string>> = {
  CAIC: "https://avalanche.state.co.us/observations/view-field-reports",
};

export type Band = "upper" | "middle" | "lower";
export type DangerWord = "low" | "moderate" | "considerable" | "high" | "extreme";

/** The API's word for each level, 1 to 5. A band with no rating is `{level: null, "noRating"}`. */
export const RATINGS: readonly DangerWord[] = [
  "low",
  "moderate",
  "considerable",
  "high",
  "extreme",
];

/** What a band's rating is. Only "rated" has a level and a danger colour. */
export type RatingState = "rated" | "noRating" | "earlySeason" | "unknown";

export interface ApiDangerBand {
  /** 1 (Low) to 5 (Extreme), or null when the band is not rated. */
  level: number | null;
  /** Missing means it follows from the level. */
  state?: RatingState;
  /** The center's own words, such as "3 - Considerable" or "Spring". Null when it gave none. */
  display?: string | null;
}

export interface ApiDangerDay {
  /**
   * "today" or "tomorrow": avalanche.org's days of the forecast. A dated Canadian day is "today",
   * "tomorrow" or "later" against the forecast's own time zone.
   */
  day: string;
  /** YYYY-MM-DD, or null when the source gives no date. */
  date?: string | null;
  /** The center's name for the day, such as "Saturday", or empty. */
  label?: string;
  lower: ApiDangerBand;
  middle: ApiDangerBand;
  upper: ApiDangerBand;
}

export interface ApiAvalancheProblem {
  name: string;
  /** 1 is the primary problem. */
  rank: number;
  /** "veryLikely", or null when the center gave none. */
  likelihood: string | null;
  /** The likelihood in words when it isn't one value of the scale: "Very likely to likely". */
  likelihoodText?: string | null;
  size: { min: number; max: number } | null;
  /** "north upper" style keys: an aspect and an elevation band. */
  locations: string[];
  /** HTML with basic tags only. */
  discussion: string;
}

/** "special" is a US center's special avalanche bulletin; "info" is any other note. */
export const NOTICE_KINDS = ["warning", "watch", "special", "info"] as const;
export type NoticeKind = (typeof NOTICE_KINDS)[number];

export interface ApiAvalancheForecast {
  zone: { name: string; url: string | null };
  center: { id: string; name: string; url: string | null };
  /** Empty when the center names no one. */
  author: string;
  /** ISO, or null when the center gave no publish time. */
  issuedAt: string | null;
  /** ISO, or null when the center gave no expiry time. */
  expiresAt: string | null;
  expired: boolean;
  kind: "forecast" | "summary";
  linkOnly: boolean;
  overallDanger: ApiDangerBand | null;
  danger: ApiDangerDay[];
  /**
   * Today's danger from the forecast this one replaced, when this one starts tomorrow (MEDI-885): when
   * that one ended, and the midnight its rating holds until. Null or missing otherwise, also when Medi
   * saved none.
   */
  endedToday?: { danger: ApiDangerDay; endedAt: string; until: string } | null;
  problems: ApiAvalancheProblem[];
  bottomLine: string;
  discussion: string;
  /** The original on the center's site, http or https only. */
  forecastUrl: string;
  /** Where Medi got it: avalanche.org or Avalanche Canada. */
  source: { name: string; url: string };
  /** The center's own band names, top first, or null for the default names. */
  bandNames: Record<Band, string> | null;
  /** The forecaster's confidence in the center's words, or null. */
  confidence: string | null;
  travelAdvice: string[];
  /** The center's other texts, HTML. */
  summaries: { title: string; content: string }[];
  /** The center's notices in effect, HTML. An empty content means its text could not be read. */
  notices: { kind: NoticeKind; content: string }[];
  /** The center's message for a forecast that lasts a long time, HTML, or empty. */
  message: string;
  /** The other source's forecast, when both cover the point. */
  otherForecast: { name: string; url: string } | null;
}

// "no_zone", "off_season" and "no_forecast" are the API's 404 codes. "unavailable": anything else.
export type AvalancheFailure = "no_zone" | "off_season" | "no_forecast" | "unavailable";

// "rate_limited": the user's per-minute API limit, with when to try again (MEDI-487).
export type AvalancheResult =
  | { ok: true; forecast: ApiAvalancheForecast }
  | { ok: false; failure: AvalancheFailure }
  | RateLimited;

/** Port: where a point's avalanche forecast comes from. lib/medi-api-client.ts is the adapter. */
export interface AvalancheForecastSource {
  getAvalancheForecast(coordinates: Coordinates): Promise<AvalancheResult>;
}

/**
 * Whether the page has the avalanche part: for a US or Canadian point (the API picks avalanche.org
 * or Avalanche Canada), never for one outside them. A failed weather forecast doesn't hide it, so the
 * avalanche forecast still shows when the weather is at its daily limit. The page asks before it
 * knows this, so the answer for a point outside them is dropped (MEDI-945).
 */
export function showsAvalanche(state: ForecastState): boolean {
  if (state.status === "form") return false;
  if (state.status === "failed") return state.failure !== "not_covered";
  return true;
}

/** The avalanche forecast for the typed point, or null when it doesn't parse (no call then). */
export async function lookUpAvalanche(
  input: LookupInput,
  source: AvalancheForecastSource,
): Promise<AvalancheResult | null> {
  const parsed = parseCoordinates(input);
  return parsed.ok ? source.getAvalancheForecast(parsed.coordinates) : null;
}

/** The scale's words, Low to Extreme: level 1 is the first. */
export const DANGER_WORDS = ["Low", "Moderate", "Considerable", "High", "Extreme"];

export const BAND_NAMES: Record<Band, string> = {
  upper: "Above treeline",
  middle: "Near treeline",
  lower: "Below treeline",
};

export interface DangerRow {
  band: Band;
  bandName: string;
  /** 1 to 5, or null for a band with no level: no rating, early season or a value Medi doesn't know. */
  level: number | null;
  state: RatingState;
  label: string;
}

/** "3 Considerable", the scale's number and word; anything else is "No rating". */
export function dangerLabel(level: number | null): string {
  const word = level === null ? undefined : DANGER_WORDS[level - 1];
  return word ? `${level} ${word}` : "No rating";
}

function rated(level: number | null): number | null {
  return level !== null && Number.isInteger(level) && level >= 1 && level <= 5 ? level : null;
}

const STATE_WORDS: Record<Exclude<RatingState, "rated">, string> = {
  noRating: "No rating",
  earlySeason: "Early season",
  unknown: "Unknown rating",
};

/**
 * One band's row. The center's own words win, so a rating is never reworded; a band with no level
 * (no rating, early season or a value Medi doesn't know) never has one, whatever the answer says.
 */
export function bandRow(band: Band, value: ApiDangerBand, bandName: string): DangerRow {
  const state: RatingState = value.state ?? (rated(value.level) === null ? "noRating" : "rated");
  const level = state === "rated" ? rated(value.level) : null;
  const words = value.display?.trim();
  const own = level === null && state === "rated" ? "noRating" : state;
  const label = words || (own === "rated" ? dangerLabel(level) : STATE_WORDS[own]);
  return { band, bandName, level, state: own, label };
}

/** One day's danger, top band first, under the center's band names when it has its own. */
export function dangerRows(
  day: ApiDangerDay,
  names: Record<Band, string> | null = null,
): DangerRow[] {
  return (["upper", "middle", "lower"] as const).map((band) =>
    bandRow(band, day[band], names?.[band] || BAND_NAMES[band]),
  );
}

/** Whether no band of the day has a rating, early season, or any words of the center's. */
export function noRating(rows: DangerRow[]): boolean {
  return rows.every((row) => row.level === null && row.state === "noRating");
}

/** A day's danger in one line, top band first: "4 High above treeline, 3 Considerable near and below treeline". */
export function dangerText(rows: DangerRow[]): string {
  if (noRating(rows)) return "No rating";
  const ours = rows.every((row) => row.bandName === BAND_NAMES[row.band]);
  if (!ours) return rows.map((row) => `${row.label} ${row.bandName.toLowerCase()}`).join(", ");
  const groups: { label: string; bands: string[] }[] = [];
  for (const row of rows) {
    const band = row.bandName.replace(" treeline", "").toLowerCase();
    const last = groups.at(-1);
    if (last?.label === row.label) last.bands.push(band);
    else groups.push({ label: row.label, bands: [band] });
  }
  return groups
    .map(({ label, bands }) => {
      const tail = bands.at(-1)!;
      const where = bands.length > 1 ? `${bands.slice(0, -1).join(", ")} and ${tail}` : tail;
      return `${label} ${where} treeline`;
    })
    .join(", ");
}

export const ASPECTS = [
  "north",
  "northeast",
  "east",
  "southeast",
  "south",
  "southwest",
  "west",
  "northwest",
] as const;
export type Aspect = (typeof ASPECTS)[number];

/** A five-step bar: which steps are filled, the words under it and what a screen reader hears. */
export interface StepScale {
  /** The words under the bar, such as "Possible" or "1 to 2". */
  words: string;
  /** Five steps, lowest first; null when the words name no step Medi knows, so no bar shows. */
  steps: boolean[] | null;
  /** The bar's text alternative, such as "Likelihood: possible". */
  label: string;
}

/** The likelihood bar's five steps, lowest first: Unlikely, Possible, Likely, Very likely, Certain. */
const LIKELIHOOD_INDEX: Record<string, number> = {
  unlikely: 0,
  possible: 1,
  likely: 2,
  "very likely": 3,
  "almost certain": 4,
  certain: 4,
};

function fill(low: number, high: number): boolean[] {
  return [0, 1, 2, 3, 4].map((i) => i >= low && i <= high);
}

/**
 * The likelihood steps the center names, filled from the lowest to the highest: "possible" fills
 * the second step, and Avalanche Canada's "Very likely to likely" fills the third and fourth.
 * Null when the words name no step.
 */
export function likelihoodSteps(words: string): boolean[] | null {
  const spaced = words.replace(/([a-z])([A-Z])/g, "$1 $2").toLowerCase();
  const found = [
    ...spaced.matchAll(/\b(almost certain|certain|very likely|unlikely|likely|possible)\b/g),
  ].map((m) => LIKELIHOOD_INDEX[m[1]!]!);
  if (found.length === 0) return null;
  return fill(Math.min(...found), Math.max(...found));
}

/** "1 to 1.5", or "2" when both ends are the same. */
export function sizeRange(size: { min: number; max: number }): string {
  const low = Math.min(size.min, size.max);
  const high = Math.max(size.min, size.max);
  return low === high ? `${low}` : `${low} to ${high}`;
}

/**
 * The size steps, 1 to 5, filled from the smallest size to the largest. A half size such as 1.5
 * fills the steps on both sides of it. Null when a size is outside 1 to 5.
 */
export function sizeSteps(size: { min: number; max: number }): boolean[] | null {
  const low = Math.floor(Math.min(size.min, size.max));
  const high = Math.ceil(Math.max(size.min, size.max));
  if (!Number.isFinite(low) || !Number.isFinite(high) || low < 1 || high > 5) return null;
  return fill(low - 1, high - 1);
}

export interface AvalancheProblem {
  rank: number;
  name: string;
  /** "Very likely", or null when the center gave none. */
  likelihood: string | null;
  /** "Size 1 to 1.5", or null when the center gave none. */
  size: string | null;
  /** The likelihood bar, or null when the center gave no likelihood. */
  likelihoodScale: StepScale | null;
  /** The size bar, or null when the center gave no size. */
  sizeScale: StepScale | null;
  /** "north upper" style keys, as the API sends them. */
  locations: Set<string>;
  /** Plain list for screen readers, such as "north, northeast above treeline". */
  locationText: string;
  /** The center's notes as HTML, or empty. */
  discussion: string;
}

/** "veryLikely" reads "Very likely". The API's words, only spaced and capitalised. */
export function likelihoodWords(likelihood: string): string {
  const spaced = likelihood.replace(/([a-z])([A-Z])/g, "$1 $2").toLowerCase();
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

/** "Size 1 to 1.5", or "Size 2" when both ends are the same. */
export function sizeWords(size: { min: number; max: number }): string {
  return `Size ${sizeRange(size)}`;
}

/** The problems, primary first, in the center's words. */
export function toProblems(problems: ApiAvalancheProblem[]): AvalancheProblem[] {
  return [...problems]
    .sort((a, b) => a.rank - b.rank)
    .map((p) => {
      const locations = new Set(p.locations);
      const parts = (["upper", "middle", "lower"] as const)
        .map((band) => {
          const aspects = ASPECTS.filter((a) => locations.has(`${a} ${band}`));
          return aspects.length ? `${aspects.join(", ")} ${BAND_NAMES[band].toLowerCase()}` : "";
        })
        .filter(Boolean);
      const likelihood = p.likelihood
        ? likelihoodWords(p.likelihood)
        : p.likelihoodText?.trim() || null;
      return {
        rank: p.rank,
        name: p.name,
        likelihood,
        size: p.size ? sizeWords(p.size) : null,
        likelihoodScale: likelihood
          ? {
              words: likelihood,
              steps: likelihoodSteps(likelihood),
              label: `Likelihood: ${likelihood.toLowerCase()}`,
            }
          : null,
        sizeScale: p.size
          ? {
              words: sizeRange(p.size),
              steps: sizeSteps(p.size),
              label: `Size: ${sizeRange(p.size)}`,
            }
          : null,
        locations,
        locationText: parts.join("; "),
        discussion: p.discussion,
      };
    });
}

/** The center's field reports page, or its own site when Medi knows of none. */
export function observationsLink(
  center: ApiAvalancheForecast["center"],
): { url: string; reports: boolean } | null {
  const page = OBSERVATION_PAGES[center.id.toUpperCase()];
  if (page) return { url: page, reports: true };
  return center.url ? { url: center.url, reports: false } : null;
}

/** The zone's name, unless it only repeats the center's id, as CAIC's "CAIC zone" does. */
export function zoneName(forecast: ApiAvalancheForecast): string | null {
  const name = forecast.zone.name.trim();
  if (!name) return null;
  if (name.toLowerCase() === `${forecast.center.id} zone`.toLowerCase()) return null;
  return name;
}

/** One day's danger under its heading, such as "Today, Tue Dec 29". */
export interface DangerDayShown {
  heading: string;
  rows: DangerRow[];
  /** Set when the rating is from a forecast that has ended: at what time, and until when it holds. */
  ended?: { at: string; until: string };
}

/** The clock the day headings are read against: now, and the point's time zone. */
export interface DayClock {
  now: Date;
  zone: string;
}

const DATE = /^\d{4}-\d{2}-\d{2}$/;

/** The calendar date of a moment in a time zone, YYYY-MM-DD, or null for a bad time or zone. */
export function dateIn(at: Date, zone: string): string | null {
  if (!Number.isFinite(at.getTime())) return null;
  try {
    const parts = new Intl.DateTimeFormat("en-US", {
      timeZone: zone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
    }).formatToParts(at);
    const part = (type: string) => parts.find((p) => p.type === type)?.value;
    return `${part("year")}-${part("month")}-${part("day")}`;
  } catch {
    return null;
  }
}

function addDays(date: string, days: number): string {
  const at = new Date(`${date}T12:00:00Z`);
  at.setUTCDate(at.getUTCDate() + days);
  return at.toISOString().slice(0, 10);
}

/**
 * The date of an avalanche.org forecast's own day, which its answer doesn't give: the date halfway
 * between its issue and expiry times, in the point's zone. Colorado issues at 4:30 PM for the next
 * day and a morning center for the same day; both land on the day they forecast.
 */
export function forecastDate(forecast: ApiAvalancheForecast, zone: string): string | null {
  if (!forecast.issuedAt || !forecast.expiresAt) return null;
  const start = Date.parse(forecast.issuedAt);
  const end = Date.parse(forecast.expiresAt);
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) return null;
  return dateIn(new Date((start + end) / 2), zone);
}

/** The day a forecast in force is for, against the clock's; "earlier" when it is older than yesterday's. */
export type ForecastDay = "earlier" | "yesterday" | "today" | "tomorrow";

/** The date of the last noon in a zone before a moment. At noon exactly it is the day before's. */
function noonBefore(time: string, zone: string): string | null {
  const at = new Date(Date.parse(time) - 1);
  const date = dateIn(at, zone);
  if (!date) return null;
  const hour = new Intl.DateTimeFormat("en-US", {
    timeZone: zone,
    hour: "2-digit",
    hourCycle: "h23",
  }).format(at);
  return Number(hour) < 12 ? addDays(date, -1) : date;
}

/**
 * Which day a forecast in force is for (MEDI-781). It is for the days whose noon, in the point's zone, falls
 * while it is in force; one with no noon in it, such as an update at 1 PM that ends at dawn, is for the date
 * halfway through. The email has the same rule and shares these test cases (avalancheFreshness in
 * apps/api/internal/digest/freshness.go): change both. Null without a clock, without both times, past the
 * expiry, and for a day after tomorrow.
 */
export function forecastDay(
  forecast: ApiAvalancheForecast,
  clock: DayClock | null,
): ForecastDay | null {
  if (!clock || !forecast.issuedAt || !forecast.expiresAt) return null;
  if (clock.now.getTime() >= Date.parse(forecast.expiresAt)) return null;
  const today = dateIn(clock.now, clock.zone);
  const before = noonBefore(forecast.issuedAt, clock.zone);
  let last = noonBefore(forecast.expiresAt, clock.zone);
  if (!today || !before || !last) return null;
  let first: string | null = addDays(before, 1);
  if (first > last) first = last = forecastDate(forecast, clock.zone);
  if (!first || !last) return null;
  if (first > today) return first === addDays(today, 1) ? "tomorrow" : null;
  if (last >= today) return "today";
  // One for several days that ends this morning is older than yesterday's.
  return first === addDays(today, -1) ? "yesterday" : "earlier";
}

/** "Tue Dec 29" for a YYYY-MM-DD date. */
export function dateWords(date: string): string {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: "UTC",
    weekday: "short",
    month: "short",
    day: "numeric",
  }).formatToParts(new Date(`${date}T12:00:00Z`));
  const part = (type: string) => parts.find((p) => p.type === type)?.value;
  return `${part("weekday")} ${part("month")} ${part("day")}`;
}

/**
 * A day's heading: "Today, Tue Dec 29", "Tomorrow, Wed Dec 30", or "Thu Dec 31" further on. With no
 * date, the center's name for the day, or "Next day" and "Later".
 */
export function dayHeading(date: string | null, fallback: string, today: string | null): string {
  if (!date) return fallback;
  const words = dateWords(date);
  if (date === today) return `Today, ${words}`;
  if (today && date === addDays(today, 1)) return `Tomorrow, ${words}`;
  return words;
}

/** What a warning, watch or bulletin is called. They mean different things, so each has its own words. */
const NOTICE_TITLES: Record<Exclude<NoticeKind, "info">, string> = {
  warning: "Avalanche warning",
  watch: "Avalanche watch",
  special: "Special avalanche bulletin",
};

/** A warning, watch or bulletin in effect, for above the ratings. */
export interface WarningShown {
  title: string;
  /** The center's text, HTML; it has no words when Medi couldn't read them. */
  content: string;
}

/** The warnings, watches and bulletins in effect, each under its own name. Notes are left out. */
export function warningsShown(forecast: ApiAvalancheForecast): WarningShown[] {
  const canadian = forecast.source.name === "Avalanche Canada";
  return forecast.notices.flatMap(({ kind, content }) => {
    if (kind === "info") return [];
    // Avalanche Canada's own name for its warning.
    const title =
      kind === "warning" && canadian ? "Special public avalanche warning" : NOTICE_TITLES[kind];
    return [{ title, content }];
  });
}

export type AvalancheShown =
  | {
      kind: "forecast";
      forecast: ApiAvalancheForecast;
      /** The day it is for; null without a clock or when it can't be told. */
      forDay: ForecastDay | null;
      /**
       * The first two days, drawn side by side, each headed with its own date. A forecast issued in the
       * evening starts tomorrow: today's danger from the one it replaced then comes first. Empty when it
       * sent no day.
       */
      days: DangerDayShown[];
      /** Why there is nothing for today, when the forecast starts later and Medi has none saved; else null. */
      noToday: string | null;
      /** Any days after those two, one line each. */
      later: DangerDayShown[];
    }
  | {
      kind: "link_only";
      forecast: ApiAvalancheForecast;
      forDay: ForecastDay | null;
      overall: DangerRow;
    }
  | { kind: "summary"; forecast: ApiAvalancheForecast; forDay: ForecastDay | null }
  | { kind: "expired"; forecast: ApiAvalancheForecast }
  | { kind: "no_zone" }
  | { kind: "off_season" }
  | { kind: "no_forecast" }
  | { kind: "rate_limited"; retryAfterSeconds: number | null }
  | { kind: "failed" };

/** The date a day's danger is for: its own, or counted from the forecast's; null when neither says. */
function dangerDate(day: ApiDangerDay, own: string | null): string | null {
  if (
    day.date &&
    DATE.test(day.date) &&
    dateIn(new Date(`${day.date}T12:00:00Z`), "UTC") === day.date
  ) {
    return day.date;
  }
  if (!own) return null;
  return day.day === "today" ? own : day.day === "tomorrow" ? addDays(own, 1) : null;
}

/** Today's danger from the forecast that ended, while it is still today in the point's zone; else null. */
function endedToday(forecast: ApiAvalancheForecast, clock: DayClock | null) {
  const ended = forecast.endedToday;
  if (!ended || !clock || clock.now.getTime() >= Date.parse(ended.until)) return null;
  return ended.danger.date === dateIn(clock.now, clock.zone) ? ended : null;
}

/** Until when `todaysDanger` holds: the forecast's own end, or midnight for one that has ended. */
export const todaysDangerUntil = (forecast: ApiAvalancheForecast): string | null =>
  forecast.endedToday?.until ?? forecast.expiresAt;

/** "4:30 PM" in a zone. */
const clockTime = (iso: string, zone: string): string =>
  new Intl.DateTimeFormat("en-US", {
    hour: "numeric",
    minute: "2-digit",
    timeZone: knownZone(zone),
  }).format(new Date(iso));

/**
 * Today's highest danger level, 1 to 5, for the sub nav's Avalanche link (MEDI-706). Null when there
 * is no current rating: an expired or missing forecast, one with no ratings, or one for other days.
 * A forecast that doesn't say its date counts as today's, since it hasn't expired.
 */
export function todaysDanger(result: AvalancheResult | null, clock: DayClock): number | null {
  const shown = avalancheShown(result, clock);
  if (shown.kind === "link_only") return shown.overall.level;
  if (shown.kind !== "forecast") return null;
  const { forecast } = shown;
  const today = dateIn(clock.now, clock.zone);
  const own = forecastDate(forecast, clock.zone);
  const day =
    endedToday(forecast, clock)?.danger ??
    forecast.danger.find((d) => {
      const date = dangerDate(d, own);
      return date ? date === today : d.day === "today";
    });
  const levels = day ? dangerRows(day).flatMap((row) => row.level ?? []) : [];
  return levels.length > 0 ? Math.max(...levels) : null;
}

/**
 * What the avalanche section shows. An expired forecast is only that it expired, with no rating
 * and none of its old text, whatever else the answer has. With a clock, a day's heading says
 * "Today" or "Tomorrow"; without one it has only the date.
 */
export function avalancheShown(
  result: AvalancheResult | null,
  clock: DayClock | null = null,
): AvalancheShown {
  if (!result) return { kind: "failed" };
  if (!result.ok) {
    if (result.failure === "rate_limited") {
      return { kind: "rate_limited", retryAfterSeconds: result.retryAfterSeconds };
    }
    return result.failure === "unavailable" ? { kind: "failed" } : { kind: result.failure };
  }
  const { forecast } = result;
  if (forecast.expired) return { kind: "expired", forecast };
  const forDay = forecastDay(forecast, clock);
  if (forecast.linkOnly) {
    const level = rated(forecast.overallDanger?.level ?? null);
    return {
      kind: "link_only",
      forecast,
      forDay,
      overall: {
        band: "upper",
        bandName: "Whole zone",
        level,
        state: level === null ? "noRating" : "rated",
        label: dangerLabel(level),
      },
    };
  }
  if (forecast.kind === "summary") return { kind: "summary", forecast, forDay };
  // avalanche.org's days have no date: "today" is the forecast's own day and "tomorrow" the next
  // one. Avalanche Canada dates each day.
  const zone = clock?.zone ?? "UTC";
  const today = clock ? dateIn(clock.now, zone) : null;
  const own = forecastDate(forecast, zone);
  const order = ["today", "tomorrow", "later"];
  const sent = forecast.danger
    .filter((d) => order.includes(d.day))
    .sort((a, b) => order.indexOf(a.day) - order.indexOf(b.day));
  const days = sent.map((d, i): DangerDayShown => {
    const fallback =
      d.label?.trim() || (i === 0 ? "First day" : d.day === "later" ? "Later" : "Next day");
    return {
      heading: dayHeading(dangerDate(d, own), fallback, today),
      rows: dangerRows(d, forecast.bandNames),
    };
  });
  const ended = endedToday(forecast, clock);
  if (ended) {
    days.unshift({
      heading: dayHeading(today, "Today", today),
      rows: dangerRows(ended.danger, forecast.bandNames),
      ended: { at: clockTime(ended.endedAt, zone), until: ended.until },
    });
  }
  const first = sent[0] ? dangerDate(sent[0], own) : null;
  const noToday =
    !ended && today && first && first > today
      ? `Medi has no saved rating for today. This forecast starts ${dateWords(first)}.`
      : null;
  return {
    kind: "forecast",
    forecast,
    forDay,
    days: days.slice(0, 2),
    noToday,
    later: days.slice(2),
  };
}
