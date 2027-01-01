// Domain for "Recent avalanches nearby" (MEDI-693): the API's GET /avalanche/activity answer
// (docs/features/avalanche-activity.md), when to ask for it, what the block says from it and which of the
// forecast's problems it matches. Pure functions only: no React, no fetch, no clock. A report is what a
// person sent in, so every sentence says "reported".

import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import { distance } from "../../lib/units";
import {
  ASPECTS,
  asksAvalanche,
  avalancheShown,
  BAND_NAMES,
  toProblems,
  type Aspect,
  type AvalancheResult,
  type Band,
  type DayClock,
} from "./avalanche-forecast";
import { reportDay } from "./avalanche-reports";
import type { ForecastState } from "./forecast";
import type { Dated } from "./freshness";
import { formatTime } from "./time-text";

/** The ranges the route takes. The page opens on the first. */
export const ACTIVITY_DAYS = [7, 30] as const;
export type ActivityDays = (typeof ACTIVITY_DAYS)[number];

/** The route's fixed 50 km, in miles. */
const RADIUS_MILES = 50 / 1.609344;
/** How many avalanches show before "Show all". */
export const AVALANCHES_SHOWN_FIRST = 5;
/** The most the block lists. Its counts cover the rest. */
export const AVALANCHES_LISTED_MAX = 200;

export const ACTIVITY_STATUSES = ["ok", "stale", "failed"] as const;

export interface ApiActivityAvalanche {
  /** The destructive size, 1 to 5 in halves, or null. */
  size: number | null;
  /** "natural", "person", "explosive", "other" or "unknown". */
  trigger: string;
  /** "N" to "NW". */
  aspects: string[];
  /** "belowTreeline", "nearTreeline" or "aboveTreeline". */
  elevations: string[];
}

export interface ApiActivityReport {
  /** The id of its source. */
  source: string;
  id: string;
  /** The original report, or its source's page when the report has no address of its own. */
  url: string;
  /** YYYY-MM-DD, the day of the observation. */
  date: string;
  distanceMiles: number;
  avalanches: ApiActivityAvalanche[];
}

/** One cell of the API's rose. Either code may be "unknown". */
export interface ApiRoseCount {
  aspect: string;
  elevation: string;
  count: number;
}

export interface ApiActivitySource {
  id: string;
  name: string;
  url: string;
  status: (typeof ACTIVITY_STATUSES)[number];
  /** ISO, or null when it was never read. */
  collectedAt: string | null;
}

export interface ApiActivity {
  /** The newest 200, newest first. */
  reports: ApiActivityReport[];
  /** Counts over every report found, listed or not. */
  summary: {
    avalanches: number;
    largestSize: number | null;
    personTriggered: number;
    rose: ApiRoseCount[];
  };
  sources: ApiActivitySource[];
}

export type ActivityResult = { ok: true; activity: ApiActivity } | { ok: false } | RateLimited;

/** Port: where a point's avalanche activity comes from. lib/medi-api-client.ts is the adapter. */
export interface ActivitySource {
  getAvalancheActivity(coordinates: Coordinates, days: ActivityDays): Promise<ActivityResult>;
}

/** The last 7 days near the typed point, or null when the page doesn't ask: where there is no forecast. */
export async function lookUpActivity(
  state: ForecastState,
  source: ActivitySource,
): Promise<ActivityResult | null> {
  if (!asksAvalanche(state)) return null;
  const parsed = parseCoordinates(state.input);
  if (!parsed.ok) return null;
  return source.getAvalancheActivity(parsed.coordinates, ACTIVITY_DAYS[0]);
}

/** The API's compass points, in the order of ASPECTS. */
const COMPASS = ["N", "NE", "E", "SE", "S", "SW", "W", "NW"];
const BANDS: Readonly<Record<string, Band>> = {
  aboveTreeline: "upper",
  nearTreeline: "middle",
  belowTreeline: "lower",
};
const TOP_FIRST = ["upper", "middle", "lower"] as const satisfies readonly Band[];

/** Where one avalanche was: indexes into ASPECTS, and bands. Either is empty when not reported. */
export interface Place {
  aspects: number[];
  bands: Band[];
}

function placeOf({ aspects, elevations }: ApiActivityAvalanche): Place {
  return {
    aspects: COMPASS.flatMap((code, i) => (aspects.includes(code) ? [i] : [])),
    bands: TOP_FIRST.filter((band) => elevations.some((code) => BANDS[code] === band)),
  };
}

/** Its cells on the rose, as the forecast's problems write them: "north upper". */
function cellsOf({ aspects, bands }: Place): string[] {
  return aspects.flatMap((i) => bands.map((band) => `${ASPECTS[i]} ${band}`));
}

const nameOf = (i: number): Aspect => ASPECTS[i % ASPECTS.length]!;
const bandWords = (band: Band) => BAND_NAMES[band].toLowerCase();

/** "north slopes", "north and northeast slopes" or "north to east slopes", clockwise. */
function arcWords(from: number, width: number): string {
  if (width === 1) return `${nameOf(from)} slopes`;
  const last = nameOf(from + width - 1);
  return `${nameOf(from)} ${width === 2 ? "and" : "to"} ${last} slopes`;
}

/** The widest run of aspects a pattern may name: half the compass. Wider says nothing. */
const WIDEST_ARC = 4;

/**
 * Where more than half of the avalanches were: "Most on north to east slopes near treeline". It names the
 * fewest aspects it can, with the elevation band when more than half were in that one too, else the band
 * alone. One without an aspect or band counts as elsewhere, so "most" always means most of them all. Null
 * when no place holds more than half.
 */
export function patternWords(places: readonly Place[], partial = false): string | null {
  const inArc = (p: Place, from: number, width: number) =>
    p.aspects.length > 0 && p.aspects.every((i) => (i - from + 8) % 8 < width);
  const inBand = (p: Place, band: Band) => p.bands.length === 1 && p.bands[0] === band;
  const groups = Array.from({ length: WIDEST_ARC }, (_, i) => i + 1).flatMap((width) => {
    const arcs = ASPECTS.map((_, from) => ({
      words: `on ${arcWords(from, width)}`,
      holds: (p: Place) => inArc(p, from, width),
    }));
    const withBand = arcs.flatMap(({ words, holds }) =>
      TOP_FIRST.map((band) => ({
        words: `${words} ${bandWords(band)}`,
        holds: (p: Place) => holds(p) && inBand(p, band),
      })),
    );
    return [withBand, arcs];
  });
  groups.push(TOP_FIRST.map((band) => ({ words: bandWords(band), holds: (p) => inBand(p, band) })));
  for (const group of groups) {
    const counted = group.map(({ words, holds }) => ({
      words,
      count: places.filter(holds).length,
    }));
    const best = counted.reduce((a, b) => (b.count > a.count ? b : a));
    if (best.count * 2 <= places.length) continue;
    // Two equal runs, such as north to northeast and northeast to east: a wider one holds both.
    if (counted.filter(({ count }) => count === best.count).length > 1) continue;
    if (places.length === 1) return best.words.charAt(0).toUpperCase() + best.words.slice(1);
    const lead = best.count === places.length ? "All" : "Most";
    return `${lead}${partial ? ` of the newest ${places.length}` : ""} ${best.words}`;
  }
  return null;
}

/** One of the forecast's problems: what a reported avalanche is matched against. */
export interface ProblemPlaces {
  name: string;
  /** "north upper" style keys. */
  locations: string[];
}

/** The forecast's problems for the block, and how to speak of them. */
export interface ForecastProblems {
  /** "today's", "tomorrow's" or "the forecast's": the day the forecast is for. */
  whose: string;
  /** Primary first, only those with a place. */
  problems: ProblemPlaces[];
  /** When the forecast's valid time ends: ISO, or null. */
  until: string | null;
}

/** The problems of a forecast in force. Null for an expired or missing one, or one with no places. */
export function forecastProblems(
  result: AvalancheResult | null,
  clock: DayClock,
): ForecastProblems | null {
  const shown = avalancheShown(result, clock);
  if (shown.kind !== "forecast" && shown.kind !== "summary") return null;
  const problems = toProblems(shown.forecast.problems)
    .filter((p) => p.locations.size > 0)
    .map((p) => ({ name: p.name, locations: [...p.locations] }));
  if (problems.length === 0) return null;
  const day = shown.forDay === "today" || shown.forDay === "tomorrow" ? shown.forDay : null;
  return {
    whose: day ? `${day}'s` : "the forecast's",
    problems,
    until: shown.forecast.expiresAt,
  };
}

/**
 * "4 of 6 match today's persistent slab problem." for the problem that the most avalanches match, the
 * first of equals. An avalanche matches when one of its aspects and bands is among the problem's. Null
 * when none does.
 */
export function matchWords(
  cells: readonly string[][],
  { whose, problems }: ForecastProblems,
  partial: boolean,
): string | null {
  let best = { name: "", count: 0 };
  for (const { name, locations } of problems) {
    const places = new Set(locations);
    const count = cells.filter((own) => own.some((cell) => places.has(cell))).length;
    if (count > best.count) best = { name, count };
  }
  if (best.count === 0) return null;
  const verb = best.count === 1 ? "matches" : "match";
  const all = partial ? `the newest ${cells.length}` : cells.length;
  return `${best.count} of ${all} ${verb} ${whose} ${best.name.toLowerCase()} problem.`;
}

export interface ListedAvalanche {
  key: string;
  /** "Thursday, Dec 24". */
  day: string;
  /** "4.2 miles away". */
  away: string;
  /** "Size 2, triggered by a person, north aspect, near treeline". */
  facts: string;
  url: string;
  /** Whether `url` is this report, not only its source's page. */
  original: boolean;
}

/** What the block shows for one range. */
export type RecentShown =
  | { kind: "failed" }
  | { kind: "rate_limited"; retryAfterSeconds: number | null }
  | {
      kind: "shown";
      days: ActivityDays;
      /** Every avalanche found, listed or not. */
      count: number;
      /** The pattern, one short sentence after the other. */
      pattern: string;
      /** The rose's filled cells. */
      rose: string[];
      /** The rose in words, a line for each band: "Above treeline: north 3, northeast 2." */
      places: string[];
      /** The cells of each avalanche Medi was sent in full, for the match. Empty ones too. */
      cells: string[][];
      /** Newest first. */
      listed: ListedAvalanche[];
      credits: { name: string; url: string }[];
      /** Sources whose reports may be missing, and when each was last read; null when never. */
      late: { name: string; readAt: Dated | null }[];
    };

const TRIGGERS: Readonly<Record<string, string>> = {
  natural: "natural",
  person: "triggered by a person",
  explosive: "triggered by explosives",
  other: "other trigger",
};

/** "Size 2, triggered by a person, north aspect, near treeline": the Areas map's list (MEDI-695). */
export const avalancheFacts = (avalanche: ApiActivityAvalanche): string =>
  factsOf(avalanche, placeOf(avalanche));

function factsOf({ size, trigger }: ApiActivityAvalanche, { aspects, bands }: Place): string {
  const names = aspects.map(nameOf);
  const facts = [
    size === null ? "" : `size ${size}`,
    TRIGGERS[trigger] ?? "",
    names.length > 0 ? `${names.join(" and ")} ${names.length === 1 ? "aspect" : "aspects"}` : "",
    bands.map(bandWords).join(" and "),
  ]
    .filter(Boolean)
    .join(", ");
  if (!facts) return "No size, trigger or slope reported";
  return facts.charAt(0).toUpperCase() + facts.slice(1);
}

function patternText(
  { avalanches, largestSize, personTriggered }: ApiActivity["summary"],
  places: readonly Place[],
  days: ActivityDays,
): string {
  const where = patternWords(places, places.length < avalanches);
  return [
    `${avalanches} ${avalanches === 1 ? "avalanche" : "avalanches"} reported within ${distance(RADIUS_MILES)} in the last ${days} days.`,
    largestSize === null
      ? ""
      : avalanches === 1
        ? `Size ${largestSize}.`
        : `Largest size ${largestSize}.`,
    where ? `${where}.` : "",
    personTriggered === 0
      ? ""
      : `${personTriggered} triggered by ${personTriggered === 1 ? "a person" : "people"}.`,
  ]
    .filter(Boolean)
    .join(" ");
}

/** The steps of a filled cell's strength on the Areas map's rose. */
const STRENGTH_STEPS = 4;

/**
 * The rose's cells and their words, from the API's counts. A cell without both codes can't be drawn.
 * `strengths` is each cell's share of the largest one, in quarters.
 */
export function roseOf(rose: readonly ApiRoseCount[]): {
  cells: string[];
  places: string[];
  strengths: Map<string, number>;
} {
  const counted = rose.flatMap(({ aspect, elevation, count }) => {
    const i = COMPASS.indexOf(aspect);
    const band = BANDS[elevation];
    return i >= 0 && band && count > 0 ? [{ i, band, count }] : [];
  });
  const places = TOP_FIRST.flatMap((band) => {
    const own = counted.filter((c) => c.band === band).sort((a, b) => a.i - b.i);
    if (own.length === 0) return [];
    return [`${BAND_NAMES[band]}: ${own.map((c) => `${nameOf(c.i)} ${c.count}`).join(", ")}.`];
  });
  const key = (c: (typeof counted)[number]) => `${nameOf(c.i)} ${c.band}`;
  const most = Math.max(0, ...counted.map((c) => c.count));
  const strength = (count: number) => Math.ceil((count / most) * STRENGTH_STEPS) / STRENGTH_STEPS;
  return {
    cells: counted.map(key),
    places,
    strengths: new Map(counted.map((c) => [key(c), strength(c.count)])),
  };
}

/** What the block shows from one answer, with times written in the point's zone. */
export function recentShown(
  result: ActivityResult | null,
  days: ActivityDays,
  zone: string,
): RecentShown {
  if (result && !result.ok && "failure" in result) {
    return { kind: "rate_limited", retryAfterSeconds: result.retryAfterSeconds };
  }
  if (!result?.ok) return { kind: "failed" };
  const { reports, summary, sources } = result.activity;
  // Nothing was ever read, so "none reported" would be made up.
  if (summary.avalanches === 0 && sources.every((s) => s.status === "failed")) {
    return { kind: "failed" };
  }
  const found = reports.flatMap((report) =>
    report.avalanches.map((avalanche, i) => ({ report, avalanche, i, place: placeOf(avalanche) })),
  );
  const pages = new Set(sources.map((s) => s.url));
  const rose = roseOf(summary.rose);
  return {
    kind: "shown",
    days,
    count: summary.avalanches,
    pattern: patternText(
      summary,
      found.map((f) => f.place),
      days,
    ),
    rose: rose.cells,
    places: rose.places,
    cells: found.map((f) => cellsOf(f.place)),
    listed: found.slice(0, AVALANCHES_LISTED_MAX).map(({ report, avalanche, i, place }) => ({
      key: `${report.source}-${report.id}-${i}`,
      day: reportDay(report.date),
      away: `${distance(report.distanceMiles)} away`,
      facts: factsOf(avalanche, place),
      url: report.url,
      original: !pages.has(report.url),
    })),
    credits: sources.map(({ name, url }) => ({ name, url })),
    late: sources
      .filter((s) => s.status !== "ok")
      .map(({ name, collectedAt }) => ({
        name,
        readAt: collectedAt
          ? { iso: collectedAt, text: formatTime(collectedAt, zone), oldAt: null, expires: null }
          : null,
      })),
  };
}

/** The Areas page with its map centred on a point. */
export function mapHref({ latitude, longitude }: Coordinates): string {
  return `/areas?latitude=${latitude}&longitude=${longitude}`;
}
