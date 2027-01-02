// The Avalanches layer's rules on the Areas map (MEDI-695), apart from React, MapLibre and the network:
// the port for the API's GET /avalanche/map (docs/features/avalanche-activity.md, On a map), what to ask
// it for the map in view, and what the card and the pattern panel say. A report is what a person sent
// in, so every sentence says "reported".
import type { Coordinates } from "../../lib/coordinates";
import { tooManyRequestsText, type RateLimited } from "../../lib/rate-limit";
import type {
  ApiActivityAvalanche,
  ApiActivitySource,
  ApiRoseCount,
} from "../forecast/recent-avalanches";
import { project, TOUCH_REACH_PX } from "./areas-map";
import type { MapFieldReport, MapFieldReports } from "./field-reports";

/** A box in degrees. */
export interface MapBox {
  west: number;
  south: number;
  east: number;
  north: number;
}

/** What the map shows once it has stopped moving, and how wide that is on the screen. */
export interface AreaInView extends MapBox {
  widthPx: number;
}

/** One avalanche, as the map and its card show it. */
export interface MapAvalanche extends ApiActivityAvalanche, Coordinates {
  id: string;
  /** The id of its source. */
  source: string;
  /** The original report, or its source's page when the report has no address of its own. */
  url: string;
  /** YYYY-MM-DD. */
  date: string;
  /** A code such as "stormSlab", or "". */
  problem: string;
  /** A stranger's words: shown as plain text, never as HTML. */
  text: string;
  /** The field report that tells of it, when the request asked for field reports and there is one. */
  fieldReport?: MapFieldReport;
}

/** The avalanches of one cell of the API's grid, at their average position. */
export interface MapGroup extends Coordinates {
  count: number;
}

export interface AvalancheMap {
  /** More than 500 matched, so they are in `groups` and not in `avalanches`. */
  grouped: boolean;
  /** Newest first. */
  avalanches: MapAvalanche[];
  groups: MapGroup[];
  /** Counts over every avalanche that matched, grouped or not. */
  summary: { avalanches: number; rose: ApiRoseCount[]; months: { month: number; count: number }[] };
  sources: ApiActivitySource[];
  /** Only when the request asked for them (MEDI-813). One with an avalanche here is on that avalanche. */
  fieldReports?: MapFieldReports;
}

export type AvalancheMapResult = { ok: true; map: AvalancheMap } | { ok: false } | RateLimited;

const INCLUDES = ["reports", "onlyReports"] as const;
/** Field reports beside the avalanches, or in their place. */
export type MapInclude = (typeof INCLUDES)[number];

/** What one request asks for. An empty filter isn't used, and without `include` no field report is asked for. */
export interface AvalancheMapQuery extends MapBox, AvalancheFilters {
  from: string;
  to: string;
  include?: MapInclude | undefined;
}

/** Port: the API's GET /avalanche/map. `signal` drops a request the map has moved past. */
export interface AvalancheMapSource {
  getAvalancheMap(query: AvalancheMapQuery, signal?: AbortSignal): Promise<AvalancheMapResult>;
}

/** Each filter as its select holds it: the API's own value, or "" for any. */
export interface AvalancheFilters {
  size: string;
  trigger: string;
  aspect: string;
  elevation: string;
  month: string;
}

export const NO_FILTERS: AvalancheFilters = {
  size: "",
  trigger: "",
  aspect: "",
  elevation: "",
  month: "",
};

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
/** The months in a season's order, October first. */
const SEASON_MONTHS = [10, 11, 12, 1, 2, 3, 4, 5, 6, 7, 8, 9];
const monthName = (month: number) => MONTHS[month - 1]!;

export interface FilterChoice {
  name: keyof AvalancheFilters;
  label: string;
  /** Value and words, the first one for any. */
  options: readonly (readonly [value: string, words: string])[];
}

const ASPECT_WORDS: Readonly<Record<string, string>> = {
  N: "North",
  NE: "Northeast",
  E: "East",
  SE: "Southeast",
  S: "South",
  SW: "Southwest",
  W: "West",
  NW: "Northwest",
};
const ELEVATION_WORDS: Readonly<Record<string, string>> = {
  aboveTreeline: "Above treeline",
  nearTreeline: "Near treeline",
  belowTreeline: "Below treeline",
};
const TRIGGER_WORDS: Readonly<Record<string, string>> = {
  natural: "Natural",
  person: "Person",
  explosive: "Explosives",
  other: "Other",
};
const NOT_REPORTED = "Not reported";

export const FILTERS: readonly FilterChoice[] = [
  {
    name: "size",
    label: "Smallest size",
    options: [
      ["", "Any size"],
      ...["1", "2", "3", "4"].map((size) => [size, `Size ${size} and up`] as const),
    ],
  },
  {
    name: "trigger",
    label: "Trigger",
    options: [["", "Any trigger"], ...Object.entries(TRIGGER_WORDS), ["unknown", NOT_REPORTED]],
  },
  {
    name: "aspect",
    label: "Aspect",
    options: [["", "Any aspect"], ...Object.entries(ASPECT_WORDS), ["unknown", NOT_REPORTED]],
  },
  {
    name: "elevation",
    label: "Elevation",
    options: [["", "Any elevation"], ...Object.entries(ELEVATION_WORDS), ["unknown", NOT_REPORTED]],
  },
  {
    name: "month",
    label: "Month",
    options: [
      ["", "Any month"],
      ...SEASON_MONTHS.map((month) => [String(month), monthName(month)] as const),
    ],
  },
];

/** The oldest season with reports: the one that starts in October 2010. */
const FIRST_SEASON = 2010;

/** "7", "30", "season", "all", or a past season by the year it starts in, such as "2025". */
export type AvalancheRange = string;

/** The ranges that end today: all an area's Maps view offers, and the Areas map's first ones. */
export const NEAR_RANGES = [
  ["7", "Last 7 days"],
  ["30", "Last 30 days"],
  ["season", "This season"],
] as const;

/** The season a day is in, by the year it starts in: October 1 to September 30. */
export function seasonOf(day: string): number {
  const [year, month] = day.split("-").map(Number) as [number, number];
  return month >= 10 ? year : year - 1;
}

/** "2025–26". */
const seasonName = (season: number) => `${season}–${String((season + 1) % 100).padStart(2, "0")}`;

/** The seasons before this one, newest first. */
export function pastSeasons(today: string): { value: AvalancheRange; words: string }[] {
  return Array.from({ length: Math.max(0, seasonOf(today) - FIRST_SEASON) }, (_, i) => {
    const season = seasonOf(today) - 1 - i;
    return { value: String(season), words: `${seasonName(season)} season` };
  });
}

/** The day in UTC, as the API counts days. */
export const utcDay = (now: Date): string => now.toISOString().slice(0, 10);

/** The first and last day of a range, both included. */
export function rangeDays(range: AvalancheRange, today: string): { from: string; to: string } {
  if (range === "7" || range === "30") {
    const from = new Date(Date.parse(`${today}T00:00:00Z`) - Number(range) * 86_400_000);
    return { from: utcDay(from), to: today };
  }
  if (range === "season") return { from: `${seasonOf(today)}-10-01`, to: today };
  if (range === "all") return { from: `${FIRST_SEASON}-10-01`, to: today };
  return { from: `${range}-10-01`, to: `${Number(range) + 1}-09-30` };
}

/** "in the last 7 days", for the panel's count. */
export function rangeWords(range: AvalancheRange): string {
  if (range === "7" || range === "30") return `in the last ${range} days`;
  if (range === "season") return "this season";
  if (range === "all") return `in all seasons since October ${FIRST_SEASON}`;
  return `in the ${seasonName(Number(range))} season`;
}

/** The API's largest box. */
const MAX_HEIGHT = 60;
const MAX_WIDTH = 120;

/** Whether the API answers for a box this large. */
export const fitsOneRequest = (box: MapBox): boolean =>
  box.north - box.south <= MAX_HEIGHT && box.east - box.west <= MAX_WIDTH;

/**
 * The map's box on the world, its edges rounded outward to 4 decimals (about 10 m), so the same view
 * asks the same. Null for a map with no size, such as one hidden on a phone.
 */
export function areaInView(box: MapBox, widthPx: number): AreaInView | null {
  const out = (n: number, round: (n: number) => number, limit: number) =>
    Math.max(-limit, Math.min(limit, round(n * 1e4) / 1e4));
  const area = {
    west: out(box.west, Math.floor, 180),
    south: out(box.south, Math.floor, 90),
    east: out(box.east, Math.ceil, 180),
    north: out(box.north, Math.ceil, 90),
    widthPx,
  };
  return widthPx > 0 && area.west < area.east && area.south < area.north ? area : null;
}

/** The request's query, the same for Medi's own route and the API's. */
export function queryParams(query: AvalancheMapQuery): URLSearchParams {
  const { west, south, east, north, from, to } = query;
  const params = new URLSearchParams({
    west: String(west),
    south: String(south),
    east: String(east),
    north: String(north),
    from,
    to,
  });
  for (const { name } of FILTERS) if (query[name]) params.set(name, query[name]);
  if (query.include) params.set("include", query.include);
  return params;
}

const NUMBER = /^-?\d{1,3}(\.\d{1,6})?$/;
const DAY = /^\d{4}-\d{2}-\d{2}$/;

/** A query from the browser, checked, so an odd one never reaches the API; else null. */
export function readQuery(params: URLSearchParams): AvalancheMapQuery | null {
  const edge = (name: string) => {
    const text = params.get(name) ?? "";
    return NUMBER.test(text) ? Number(text) : NaN;
  };
  const box = {
    west: edge("west"),
    south: edge("south"),
    east: edge("east"),
    north: edge("north"),
  };
  const [from, to] = [params.get("from") ?? "", params.get("to") ?? ""];
  const onWorld =
    box.west >= -180 &&
    box.east <= 180 &&
    box.south >= -90 &&
    box.north <= 90 &&
    box.west < box.east &&
    box.south < box.north;
  if (!onWorld || !fitsOneRequest(box) || !DAY.test(from) || !DAY.test(to)) return null;
  const filters = { ...NO_FILTERS };
  for (const { name, options } of FILTERS) {
    const value = params.get(name) ?? "";
    if (!options.some(([known]) => known === value)) return null;
    filters[name] = value;
  }
  const wanted = params.get("include");
  const include = INCLUDES.find((one) => one === wanted);
  if (wanted !== null && !include) return null;
  return { ...box, from, to, ...filters, include };
}

/** A numbered circle on the map: one or more of the API's groups. Field reports have a diamond. */
export interface GroupCircle extends MapGroup {
  id: string;
  /** Of field reports: how many noted cracking or collapsing. */
  unstable?: number;
}

/** The least distance between two circles' middles: a finger's 44 px, so none hides another. */
const CIRCLE_GAP_PX = 2 * TOUCH_REACH_PX;

/**
 * The circles for a grouped answer. The API's grid is 16 cells across, about 26 px each on Medi's map,
 * so circles would cover each other. The largest group takes in every other one closer than 44 px, then
 * the next largest left does, and so on. No avalanche is lost: the circles add up to the answer's count.
 */
export function groupCircles(
  groups: readonly (MapGroup & Pick<GroupCircle, "unstable">)[],
  area: AreaInView,
  /** What each id starts with: two sets on one map need two. */
  prefix = "group",
): GroupCircle[] {
  const perPx =
    (project({ latitude: 0, longitude: area.east }).x -
      project({ latitude: 0, longitude: area.west }).x) /
    area.widthPx;
  const circles: (GroupCircle & { x: number; y: number })[] = [];
  for (const group of [...groups].sort((a, b) => b.count - a.count)) {
    const at = project(group);
    const near = circles
      .map((circle) => ({ circle, away: Math.hypot(circle.x - at.x, circle.y - at.y) / perPx }))
      .filter(({ away }) => away < CIRCLE_GAP_PX)
      .sort((a, b) => a.away - b.away)[0];
    if (!near) circles.push({ ...group, ...at, id: `${prefix}-${circles.length}` });
    else {
      near.circle.count += group.count;
      if (group.unstable) near.circle.unstable = (near.circle.unstable ?? 0) + group.unstable;
    }
  }
  return circles.map(({ id, latitude, longitude, count, unstable }) => ({
    ...{ id, latitude, longitude, count },
    ...(unstable === undefined ? {} : { unstable }),
  }));
}

/**
 * The marks at the same point as one of them, itself included: one report's avalanches share their
 * point, and so do field reports whose source hides the exact place. The map draws them on top of each
 * other and the card steps through them.
 */
export function atSamePoint<T extends Coordinates>(marks: readonly T[], one: T): T[] {
  return marks.filter((m) => m.latitude === one.latitude && m.longitude === one.longitude);
}

const PROBLEM_WORDS: Readonly<Record<string, string>> = {
  stormSlab: "Storm slab",
  windSlab: "Wind slab",
  persistentSlab: "Persistent slab",
  deepPersistentSlab: "Deep persistent slab",
  wetSlab: "Wet slab",
  looseDry: "Loose dry",
  looseWet: "Loose wet",
  cornice: "Cornice",
  glide: "Glide",
};

/** "Thu, Dec 24, 2026": with its year, because a range can hold many seasons. */
export function avalancheDay(date: string): string {
  const day = new Date(`${date}T00:00:00Z`);
  if (Number.isNaN(day.getTime())) return date;
  return day.toLocaleDateString("en-US", {
    weekday: "short",
    month: "short",
    day: "numeric",
    year: "numeric",
    timeZone: "UTC",
  });
}

const words = (codes: readonly string[], names: Readonly<Record<string, string>>) =>
  codes
    .flatMap((code) => names[code] ?? [])
    .map((name, i) => (i === 0 ? name : name.toLowerCase()))
    .join(", ") || NOT_REPORTED;

/** The card's facts, each with its name. What wasn't reported says so. */
export function cardFacts(avalanche: MapAvalanche): { name: string; value: string }[] {
  const { size, trigger, aspects, elevations, problem, latitude, longitude } = avalanche;
  return [
    { name: "Size", value: size === null ? NOT_REPORTED : `${size} of 5` },
    { name: "Trigger", value: words([trigger], TRIGGER_WORDS) },
    { name: "Aspect", value: words(aspects, ASPECT_WORDS) },
    { name: "Elevation", value: words(elevations, ELEVATION_WORDS) },
    { name: "Problem", value: words([problem], PROBLEM_WORDS) },
    { name: "Location as reported", value: `${latitude.toFixed(3)}, ${longitude.toFixed(3)}` },
  ];
}

export interface MonthBar {
  month: string;
  count: number;
  /** Its share of the largest month, 0 to 1. */
  share: number;
}

/** The chart's bars, from the season's first month with any to its last; a month between has 0. */
export function monthBars(months: AvalancheMap["summary"]["months"]): MonthBar[] {
  const counts = SEASON_MONTHS.map((month) => ({
    month: monthName(month),
    count: months.find((m) => m.month === month)?.count ?? 0,
  }));
  const most = Math.max(...counts.map(({ count }) => count));
  if (most === 0) return [];
  const first = counts.findIndex(({ count }) => count > 0);
  const last = counts.findLastIndex(({ count }) => count > 0);
  return counts.slice(first, last + 1).map((bar) => ({ ...bar, share: bar.count / most }));
}

const whole = new Intl.NumberFormat("en-US");
export const countText = (count: number): string => whole.format(count);

/** "1,204 avalanches reported in this view in the last 7 days." */
export function countSentence(count: number, when: string): string {
  return `${countText(count)} ${count === 1 ? "avalanche" : "avalanches"} reported in this view ${when}.`;
}

export const CIRCLES =
  "Each circle counts those around it. Zoom in, or press a circle, to see them one by one.";
export const NONE_REPORTED =
  "No avalanches reported here in this range. Few people report in some places, so this does not mean none happened.";
export const LAYER_UNAVAILABLE = "Medi couldn't load the avalanches.";

/** What stands in place of an answer that didn't come. */
export const failureText = (result: Exclude<AvalancheMapResult, { ok: true }>): string =>
  "failure" in result ? tooManyRequestsText(result.retryAfterSeconds) : LAYER_UNAVAILABLE;

export const TOO_WIDE = "Zoom in to see avalanches: the map shows too large an area.";
export const NEEDS_BASE_MAP = "Avalanches need the background map, which couldn't load.";
