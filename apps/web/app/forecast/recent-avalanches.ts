// Domain for "Recent reports nearby" (MEDI-693, MEDI-764): the API's GET /avalanche/activity answer
// (docs/features/avalanche-activity.md), what the block says from it and which of the
// forecast's problems it matches. Pure functions only: no React, no fetch, no clock. A report is what a
// person sent in, so every sentence about avalanches says "reported". A report's title, zone and text are a
// stranger's plain text, never HTML.

import { parseCoordinates, type Coordinates, type LookupInput } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import { distance, UNIT_SYSTEM, type UnitSystem } from "../../lib/units";
import {
  ASPECTS,
  avalancheShown,
  BAND_NAMES,
  toProblems,
  type Aspect,
  type AvalancheResult,
  type Band,
  type DayClock,
} from "./avalanche-forecast";
import {
  codeWords,
  MIN_URL,
  reportDay,
  type ReportShown,
  type ReportsShown,
} from "./avalanche-reports";
import { dated, type Dated } from "./freshness";

/** The ranges the route takes. The page opens on the first. */
export const ACTIVITY_DAYS = [7, 30] as const;
export type ActivityDays = (typeof ACTIVITY_DAYS)[number];

/** The route's fixed 50 km, in miles. */
const RADIUS_MILES = 50 / 1.609344;
/** How many avalanches, and how many field reports, show before "Show all". */
export const SHOWN_FIRST = 5;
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

export const SIGNS = ["cracking", "collapsing", "none"] as const;

/** One sign of instability; "none" when the observer looked and saw neither. */
export interface ApiActivitySign {
  sign: (typeof SIGNS)[number];
  /** The source's own word, such as "Moderate", or empty. */
  strength: string;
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
  /** A stranger's plain text, as are the region and the text. Each may be empty. */
  title: string;
  /** The zone or range the source puts it in. */
  region: string;
  /** Line breaks kept. */
  text: string;
  sawAvalanche: boolean;
  instability: ApiActivitySign[];
  /** The source hides the exact place, so the distance is only roughly right. */
  approximateLocation: boolean;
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
    reports: number;
    reportsWithCracking: number;
    reportsWithCollapsing: number;
  };
  sources: ApiActivitySource[];
}

export type ActivityResult = { ok: true; activity: ApiActivity } | { ok: false } | RateLimited;

/** Port: where a point's avalanche activity comes from. lib/medi-api-client.ts is the adapter. */
export interface ActivitySource {
  getAvalancheActivity(coordinates: Coordinates, days: ActivityDays): Promise<ActivityResult>;
}

/** The last 7 days near the typed point, or null when it doesn't parse (no call then). */
export async function lookUpActivity(
  input: LookupInput,
  source: ActivitySource,
): Promise<ActivityResult | null> {
  const parsed = parseCoordinates(input);
  return parsed.ok ? source.getAvalancheActivity(parsed.coordinates, ACTIVITY_DAYS[0]) : null;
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

/** One report in the Field reports list. */
export interface FieldReport {
  /** The id of its source, and its id there. */
  source: string;
  id: string;
  /** "Thursday, Dec 24". */
  day: string;
  /** "4.2 miles away". */
  away: string;
  title: string;
  /** "Front Range.", with the activities after it for a Canadian public report, or empty. */
  context: string;
  sawAvalanche: boolean;
  /** Each avalanche in words: only a Canadian public report has them here. */
  avalanches: string[];
  /** "Signs of instability: Cracking (Moderate)", "No signs of instability", or null. */
  signs: string | null;
  text: string;
  approximate: boolean;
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
      /** Every field report found, listed or not. */
      fieldCount: number;
      /** "8 field reports within 31 miles in the last 7 days. 3 noted cracking." */
      fieldSentence: string;
      /** Newest first. */
      fieldReports: FieldReport[];
      credits: { name: string; url: string }[];
      read: SourceRead[];
    };

/** When Medi last read a source: once a day when all is well. */
export interface SourceRead {
  name: string;
  /** Null when it never did. */
  readAt: Dated | null;
  /** Some of its reports may be missing. */
  late: boolean;
}

export const sourcesRead = (sources: readonly ApiActivitySource[], zone: string): SourceRead[] =>
  sources.map(({ name, status, collectedAt }) => ({
    name,
    readAt: collectedAt ? dated("reports", collectedAt, zone) : null,
    late: status !== "ok",
  }));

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
  units: UnitSystem,
): string {
  const where = patternWords(places, places.length < avalanches);
  return [
    `${avalanches} ${avalanches === 1 ? "avalanche" : "avalanches"} reported within ${distance(RADIUS_MILES, units)} in the last ${days} days.`,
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

/** How many field reports, and how many of them noted each sign. A sign nobody noted is left out. */
function fieldText(
  { reports, reportsWithCracking, reportsWithCollapsing }: ApiActivity["summary"],
  days: ActivityDays,
  units: UnitSystem,
): string {
  if (reports === 0) return `No field reports nearby in the last ${days} days.`;
  const signs = [
    reportsWithCracking === 0 ? "" : `${reportsWithCracking} noted cracking`,
    reportsWithCollapsing === 0 ? "" : `${reportsWithCollapsing} noted collapsing`,
  ]
    .filter(Boolean)
    .join(" and ");
  return [
    `${reports} field ${reports === 1 ? "report" : "reports"} within ${distance(RADIUS_MILES, units)} in the last ${days} days.`,
    signs ? `${signs}.` : "None noted cracking or collapsing.",
  ].join(" ");
}

function signWords(signs: readonly ApiActivitySign[]): string | null {
  const seen = signs
    .filter(({ sign }) => sign !== "none")
    .map(({ sign, strength }) => codeWords(sign) + (strength ? ` (${strength})` : ""));
  if (seen.length > 0) return `Signs of instability: ${seen.join(", ")}`;
  return signs.length > 0 ? "No signs of instability" : null;
}

/** The id of the source whose reports GET /avalanche/reports also lists, under the same ids. */
const PUBLIC_SOURCE = "avcan";

/**
 * Whether an entry counts as a field report, by the rule summary.reports is counted with. CAIC's
 * avalanches are records of their own: one listed by itself, with or without the observer's comment, has
 * an id that doesn't start as a field report's does.
 */
const isFieldReport = ({ source, id }: ApiActivityReport) =>
  source !== "caic" || id.startsWith("report-");

const published = (answer: ReportsShown | null): ReportShown[] =>
  answer?.kind === "list" ? answer.reports : [];

/** What a Canadian public report says, which replaces what the activity answer has of it. */
function publicFields(own: ReportShown) {
  const { title, context, sawAvalanche, avalanches, instability, comments } = own;
  return { title, context, sawAvalanche, avalanches, signs: instability, text: comments };
}

/**
 * The list with, for a Canadian public report, everything GET /avalanche/reports says of it: the activity
 * answer has no activities, and no signs but cracking and collapsing.
 */
export function withPublicDetails(
  reports: readonly FieldReport[],
  answer: ReportsShown | null,
): FieldReport[] {
  const byId = new Map(published(answer).map((r) => [r.id, r]));
  return reports.map((report) => {
    const own = report.source === PUBLIC_SOURCE ? byId.get(report.id) : undefined;
    return own ? { ...report, ...publicFields(own) } : report;
  });
}

/** The Canadian public reports alone, for when the activity didn't load. They cover 7 days. */
export function publicFieldReports(answer: ReportsShown | null): FieldReport[] {
  return published(answer).map((own) => ({
    source: PUBLIC_SOURCE,
    id: own.id,
    day: own.day,
    away: own.distance,
    approximate: false,
    url: MIN_URL,
    original: false,
    ...publicFields(own),
  }));
}

/** How much of a report's text shows before "Show more". */
const PREVIEW_LINES = 3;
const PREVIEW_CHARS = 160;

/** The first lines of a text, or null when that is all of it. */
export function textPreview(text: string): string | null {
  const whole = text.trim();
  let head = whole.split("\n").slice(0, PREVIEW_LINES).join("\n");
  if (head.length > PREVIEW_CHARS) {
    // At a word's end, unless that would leave little; never half of a two-part character.
    head = head.slice(0, PREVIEW_CHARS).replace(/[\uD800-\uDBFF]$/, "");
    const space = head.lastIndexOf(" ");
    if (space > PREVIEW_CHARS / 2) head = head.slice(0, space);
  }
  head = head.trimEnd();
  return head === whole ? null : `${head} …`;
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

/** What the block shows from one answer, with times in the point's zone and distances in `units`. */
export function recentShown(
  result: ActivityResult | null,
  days: ActivityDays,
  zone: string,
  units: UnitSystem = UNIT_SYSTEM,
): RecentShown {
  if (result && !result.ok && "failure" in result) {
    return { kind: "rate_limited", retryAfterSeconds: result.retryAfterSeconds };
  }
  if (!result?.ok) return { kind: "failed" };
  const { reports, summary, sources } = result.activity;
  // Nothing was ever read, so "none reported" would be made up.
  const empty = summary.avalanches === 0 && summary.reports === 0;
  if (empty && sources.every((s) => s.status === "failed")) {
    return { kind: "failed" };
  }
  const found = reports.flatMap((report) =>
    report.avalanches.map((avalanche, i) => ({ report, avalanche, i, place: placeOf(avalanche) })),
  );
  const pages = new Set(sources.map((s) => s.url));
  const rose = roseOf(summary.rose);
  const away = (miles: number) => `${distance(miles, units)} away`;
  return {
    kind: "shown",
    days,
    count: summary.avalanches,
    pattern: patternText(
      summary,
      found.map((f) => f.place),
      days,
      units,
    ),
    rose: rose.cells,
    places: rose.places,
    cells: found.map((f) => cellsOf(f.place)),
    listed: found.slice(0, AVALANCHES_LISTED_MAX).map(({ report, avalanche, i, place }) => ({
      key: `${report.source}-${report.id}-${i}`,
      day: reportDay(report.date),
      away: away(report.distanceMiles),
      facts: factsOf(avalanche, place),
      url: report.url,
      original: !pages.has(report.url),
    })),
    fieldCount: summary.reports,
    fieldSentence: fieldText(summary, days, units),
    fieldReports: reports.filter(isFieldReport).map((report) => ({
      source: report.source,
      id: report.id,
      day: reportDay(report.date),
      away: away(report.distanceMiles),
      title: report.title,
      context: report.region ? `${report.region}.` : "",
      sawAvalanche: report.sawAvalanche,
      avalanches: [],
      signs: signWords(report.instability),
      text: report.text,
      approximate: report.approximateLocation,
      url: report.url,
      original: !pages.has(report.url),
    })),
    credits: sources.map(({ name, url }) => ({ name, url })),
    read: sourcesRead(sources, zone),
  };
}

/** The Areas page with its map centred on a point and its Avalanches layer on. */
export function mapHref({ latitude, longitude }: Coordinates): string {
  return `/areas?latitude=${latitude}&longitude=${longitude}`;
}
