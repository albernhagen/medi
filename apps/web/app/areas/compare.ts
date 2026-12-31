// The Areas page's comparison table (MEDI-318, docs/product/redesign.md, "Areas page"): its
// columns, how each sorts, the sort kept on the device, the lead sentence and each cell's words.
// Pure functions only: no React, no fetch, no clock. The numbers come from the glance (MEDI-293).
import { length, lengthRange } from "../../lib/units";
import type { ApiArea } from "./areas";
import type { ApiBandDangers, ApiGlance, ApiSnowRange, GlanceResult } from "./glance";

export const SORT_KEYS = [
  "area",
  "danger",
  "last24h",
  "snowpack",
  "next24h",
  "next3d",
  "next7d",
  "freezing",
] as const;
export type SortKey = (typeof SORT_KEYS)[number];
export type SortDirection = "ascending" | "descending";
export interface AreaSort {
  key: SortKey;
  direction: SortDirection;
}

/** The column groups a phone switches between; the Area column always shows. */
export const COLUMN_GROUPS = ["snow", "safety", "freezing", "snowpack"] as const;
export type ColumnGroup = (typeof COLUMN_GROUPS)[number];
export const GROUP_LABELS: Record<ColumnGroup, string> = {
  snow: "Snow",
  safety: "Safety",
  freezing: "Freezing level",
  snowpack: "Snowpack",
};

export interface Column {
  key: SortKey;
  label: string;
  /** null for the Area column, which shows in every group. */
  group: ColumnGroup | null;
  /** The direction a first press sorts in: names A to Z, numbers most first. */
  first: SortDirection;
}

export const COLUMNS: readonly Column[] = [
  { key: "area", label: "Area", group: null, first: "ascending" },
  { key: "danger", label: "Danger today, tomorrow", group: "safety", first: "descending" },
  { key: "last24h", label: "Last 24 h", group: "snow", first: "descending" },
  // Its own group on a phone, so the Snow group doesn't get a fifth column (MEDI-475).
  { key: "snowpack", label: "Snowpack", group: "snowpack", first: "descending" },
  { key: "next24h", label: "Next 24 h", group: "snow", first: "descending" },
  { key: "next3d", label: "3 days", group: "snow", first: "descending" },
  { key: "next7d", label: "7 days", group: "snow", first: "descending" },
  { key: "freezing", label: "Freezing level", group: "freezing", first: "descending" },
];

/** The sort with no choice saved on the device: by name, A to Z. */
export const DEFAULT_SORT: Readonly<AreaSort> = { key: "area", direction: "ascending" };

/** One table row: the saved area and its glance, or null while the glance loads. */
export interface CompareRow {
  area: ApiArea;
  result: GlanceResult | null;
}

/** The loaded glance of a row, or null while it loads or when it failed. */
function glanceOf(row: CompareRow): ApiGlance | null {
  return row.result?.ok ? row.result.glance : null;
}

/** The highest rated band of a day, or null when no band has a rating on the scale. */
export function highestDanger(day: ApiBandDangers | null): number | null {
  if (!day) return null;
  const levels = [day.above, day.near, day.below].filter(
    (l): l is number => l !== null && Number.isInteger(l) && l >= 1 && l <= 5,
  );
  return levels.length > 0 ? Math.max(...levels) : null;
}

export type SnowWindow = "next24h" | "next3d" | "next7d";

/**
 * The weather window's range, only when the weather answered. For an area that follows more than
 * one elevation (MEDI-350) it is the lowest to the highest across them: the lowest model at any
 * elevation to the highest model at any. The API works the other elevations out from the stored
 * forecast, so they cost no Open-Meteo call. An elevation with no range for the window adds nothing.
 */
export function windowOf(glance: ApiGlance, key: SnowWindow): ApiSnowRange | null {
  if (glance.weather.status !== "ok") return null;
  const elevations = glance.elevations ?? [];
  if (elevations.length < 2) return glance.weather[key];
  const ranges = elevations.flatMap((e) => (e[key] ? [e[key]] : []));
  if (ranges.length === 0) return glance.weather[key];
  return {
    low: Math.min(...ranges.map((r) => r.low)),
    high: Math.max(...ranges.map((r) => r.high)),
    models: Math.max(...ranges.map((r) => r.models)),
  };
}

/** One line per followed elevation for the row's detail, or none for an area with one elevation. */
export function elevationLines(glance: ApiGlance): string[] {
  const elevations = glance.elevations ?? [];
  if (glance.weather.status !== "ok" || elevations.length < 2) return [];
  return elevations.map(
    (e) =>
      `${e.label}, ${Math.round(e.feet).toLocaleString("en-US")} ft: next 24 h ${snowRangeText(e.next24h)}, 3 days ${snowRangeText(e.next3d)}, 7 days ${snowRangeText(e.next7d)}`,
  );
}

/**
 * What a row sorts by in a column, or null when it has no value there (loading, failed or no
 * data). Snow sorts by the highest model, then the lowest; danger by today, then tomorrow; freezing
 * level by today's highest.
 */
export function sortValue(row: CompareRow, key: SortKey): number | string | null {
  if (key === "area") return row.area.name.toLocaleLowerCase("en-US");
  const glance = glanceOf(row);
  if (!glance) return null;
  switch (key) {
    case "danger": {
      const today = highestDanger(glance.avalanche.today);
      return today === null ? null : today + (highestDanger(glance.avalanche.tomorrow) ?? 0) / 10;
    }
    case "last24h":
      return glance.station?.newSnow24hInches ?? null;
    case "snowpack":
      return glance.snowpack?.percentOfNormal ?? null;
    case "freezing":
      return glance.weather.status === "ok" ? (glance.weather.freezingToday?.highFt ?? null) : null;
    default: {
      const range = windowOf(glance, key);
      return range ? range.high + range.low / 1000 : null;
    }
  }
}

/**
 * The rows in the chosen order. A row with no value in the column (still loading, failed, no data)
 * goes last in either direction; ties keep the saved order (oldest first).
 */
export function sortRows<T extends CompareRow>(rows: readonly T[], sort: AreaSort): T[] {
  const sign = sort.direction === "ascending" ? 1 : -1;
  return rows
    .map((row, index) => ({ row, index, value: sortValue(row, sort.key) }))
    .sort((a, b) => {
      if (a.value === null || b.value === null) {
        return a.value === b.value ? a.index - b.index : a.value === null ? 1 : -1;
      }
      const order =
        typeof a.value === "string" || typeof b.value === "string"
          ? String(a.value).localeCompare(String(b.value), "en-US")
          : a.value - b.value;
      return order === 0 ? a.index - b.index : sign * order;
    })
    .map(({ row }) => row);
}

/** The sort after pressing a column's header: the same column turns round, a new one starts at its first direction. */
export function nextSort(current: AreaSort, key: SortKey): AreaSort {
  if (current.key === key) {
    return {
      key,
      direction: current.direction === "ascending" ? "descending" : "ascending",
    };
  }
  const column = COLUMNS.find((c) => c.key === key);
  return { key, direction: column?.first ?? "descending" };
}

/** The localStorage key holding the chosen sort. */
export const SORT_STORAGE_KEY = "medi.areasSort";

/** The part of the browser's storage the sort uses, so tests can pass a fake. */
export type SortStore = Pick<Storage, "getItem" | "setItem">;

/** The saved sort, or null when the device holds none, it is not one this page knows, or storage throws. */
export function readSort(store: SortStore | null): AreaSort | null {
  try {
    const stored = store?.getItem(SORT_STORAGE_KEY);
    if (!stored) return null;
    const value = JSON.parse(stored) as Record<string, unknown> | null;
    const key = value?.key;
    const direction = value?.direction;
    if (!SORT_KEYS.includes(key as SortKey)) return null;
    if (direction !== "ascending" && direction !== "descending") return null;
    return { key: key as SortKey, direction };
  } catch {
    return null;
  }
}

/** Keeps the sort on the device; when storage is missing or throws, it lasts until the page closes. */
export function writeSort(store: SortStore | null, sort: AreaSort): void {
  try {
    store?.setItem(SORT_STORAGE_KEY, JSON.stringify(sort));
  } catch {
    // Nothing to do: the sort stays as chosen on this page.
  }
}

/** One decimal, as the forecast page writes snow: "1.4″". */
const TENTHS = { rounding: "tenths" } as const;

/** A snow range as the day cards write it, "2.0–5.5″", one number when they agree, or a dash. */
export function snowRangeText(range: ApiSnowRange | null): string {
  return range ? lengthRange(range.low, range.high, TENTHS) : "–";
}

/** "A", "A and B", "A, B and C". */
function listNames(names: readonly string[]): string {
  if (names.length <= 1) return names[0] ?? "";
  return `${names.slice(0, -1).join(", ")} and ${names.at(-1)}`;
}

/** Snow under 0.05 in rounds to 0.0: no snow to name. */
const SNOW_TO_NAME = 0.05;

/**
 * The lead sentence once every row has loaded: the snowiest one or two areas over 7 days, then any
 * area under an avalanche warning. Null while rows load, or when there is nothing to say.
 */
export function leadSentence(rows: readonly CompareRow[]): string | null {
  if (rows.some((row) => row.result === null)) return null;
  const loaded = rows.flatMap((row) => {
    const glance = glanceOf(row);
    return glance ? [{ name: row.area.name, glance }] : [];
  });
  const withWeek = loaded.flatMap(({ name, glance }) => {
    const week = windowOf(glance, "next7d");
    return week ? [{ name, week }] : [];
  });
  const snowiest = withWeek
    .filter(({ week }) => week.high >= SNOW_TO_NAME)
    .sort((a, b) => b.week.high - a.week.high || b.week.low - a.week.low)
    .slice(0, 2);
  let snow: string | null = null;
  if (snowiest.length > 0) {
    const named = snowiest.map(({ name, week }) => `${name} (${snowRangeText(week)})`);
    snow = `${listNames(named)} ${snowiest.length === 1 ? "gets" : "get"} the most snow over 7 days`;
  } else if (withWeek.length > 0) {
    snow = "No area has snow in the next 7 days";
  }
  const warned = loaded.filter(({ glance }) => glance.avalanche.warning).map(({ name }) => name);
  const warning =
    warned.length === 0
      ? null
      : warned.length === 1
        ? `${warned[0]} is under an avalanche warning`
        : `${listNames(warned)} are under avalanche warnings`;
  if (snow && warning) return `${snow}, and ${warning}.`;
  const only = snow ?? warning;
  return only ? `${only}.` : null;
}

/** The time the page fetched its data, such as "9:41 AM MST", in the given time zone. */
export function fetchTimeText(iso: string, timeZone?: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "";
  return date.toLocaleTimeString("en-US", {
    hour: "numeric",
    minute: "2-digit",
    timeZoneName: "short",
    ...(timeZone ? { timeZone } : {}),
  });
}

/** What a cell says when its row's glance didn't load. */
export const ROW_FAILED_MESSAGE = "Didn't load";

/**
 * What every weather cell says when the weather part has no numbers, or null when it has them. At
 * the daily limit the page says why once, above the table, so the cells only show a dash.
 */
function weatherProblem(glance: ApiGlance): string | null {
  switch (glance.weather.status) {
    case "ok":
      return null;
    case "daily_limit":
      return "–";
    case "not_covered":
      return "No forecast";
    default:
      return ROW_FAILED_MESSAGE;
  }
}

/** A forecast snow cell: the window's range, a dash when no model covers it, or why there is none. */
export function snowCellText(glance: ApiGlance, key: SnowWindow): string {
  return weatherProblem(glance) ?? snowRangeText(windowOf(glance, key));
}

/** A pin's 7-day snow range, the same as the table's 7-day cell, or "" while there is none to show. */
export function pinSnowText(result: GlanceResult | undefined): string {
  const week = result?.ok ? windowOf(result.glance, "next7d") : null;
  return week ? snowRangeText(week) : "";
}

/** The Last 24 h cell: the nearest SNOTEL station's measured new snow, or a dash. */
export function measuredSnowText(glance: ApiGlance): string {
  const measured = glance.station?.newSnow24hInches;
  return measured == null ? "–" : length(measured, TENTHS);
}

/** The Snowpack cell's three lines; null for a dash (no station in range, or the API had no snowpack). */
export interface SnowpackCell {
  /** "124% of normal", or "Too early to compare" when the normal is too small for a percent. */
  percent: string;
  /** False when there is no percent: the words show in quiet text. */
  compared: boolean;
  /** "11.8″ water". */
  water: string;
  /** "Red Mountain Pass, 0.5 mi". */
  station: string;
}

/** A station's distance: one decimal under 10 miles ("0.5 mi", "4.2 mi"), whole from there ("23 mi"). */
function milesText(miles: number): string {
  return miles >= 10 ? `${Math.round(miles)} mi` : `${Number(miles.toFixed(1))} mi`;
}

/**
 * The Snowpack cell: percent of normal, the water and the station. Never a danger colour: a low
 * snowpack isn't a rating (design.md, Avalanche danger).
 */
export function snowpackCell(glance: ApiGlance): SnowpackCell | null {
  const snowpack = glance.snowpack;
  if (!snowpack) return null;
  const percent =
    snowpack.percentOfNormal !== null
      ? `${snowpack.percentOfNormal}% of normal`
      : snowpack.percentReason === "too_early"
        ? "Too early to compare"
        : "–";
  return {
    percent,
    compared: snowpack.percentOfNormal !== null,
    water: `${length(snowpack.waterInches, { ...TENTHS, kind: "water" })} water`,
    station: `${snowpack.stationName}, ${milesText(snowpack.distanceMiles)}`,
  };
}

/** One credit per snowpack source among the loaded rows, in the order they first appear. */
export function snowpackSources(
  rows: readonly CompareRow[],
): { name: string; url: string; attribution: string }[] {
  const seen = new Map<string, { name: string; url: string; attribution: string }>();
  for (const row of rows) {
    const source = glanceOf(row)?.snowpack?.source;
    if (source?.name && !seen.has(source.name)) seen.set(source.name, source);
  }
  return [...seen.values()];
}

/** Feet to the nearest hundred with the unit, "10,400 ft". */
function hundredFeet(feet: number): string {
  return (Math.round(feet / 100) * 100).toLocaleString("en-US");
}

/**
 * A day's freezing level, lowest to highest to the nearest 100 ft: "8,200–10,400 ft", one number
 * when they round the same, a dash when no model has the day, or why the weather has no numbers.
 */
export function freezingText(glance: ApiGlance, day: "freezingToday" | "freezingTomorrow"): string {
  const problem = weatherProblem(glance);
  if (problem) return problem;
  const range = glance.weather[day];
  if (!range) return "–";
  const low = hundredFeet(range.lowFt);
  const high = hundredFeet(range.highFt);
  return `${low === high ? high : `${low}–${high}`} ft`;
}

/**
 * Where today's freezing level sits against the area's own elevation, or "" when either is unknown:
 * above it all day (rain is possible), below it all day, or crossing it.
 */
export function freezingAgainstArea(glance: ApiGlance): string {
  const range = glance.weather.status === "ok" ? glance.weather.freezingToday : null;
  const elevation = glance.elevationFeet;
  if (!range || elevation === null) return "";
  if (range.lowFt > elevation) return "Above this area all day";
  if (range.highFt < elevation) return "Below this area all day";
  return "Crosses this area today";
}

/** The Area cell's quiet line: elevation and avalanche center, "10,318 ft, CAIC". */
export function areaFacts(glance: ApiGlance): string {
  const elevation =
    glance.elevationFeet === null
      ? ""
      : `${Math.round(glance.elevationFeet).toLocaleString("en-US")} ft`;
  return [elevation, glance.avalanche.centerShortName.trim()].filter(Boolean).join(", ");
}

/**
 * The Area cell's words for a warning, watch or bulletin in effect, or null for none. Never in a
 * danger colour: those are for ratings.
 */
export function warningWords({ warning, bulletin }: ApiGlance["avalanche"]): string | null {
  if (warning) return "Avalanche warning";
  if (bulletin === "watch") return "Avalanche watch";
  return bulletin === "special" ? "Special avalanche bulletin" : null;
}
