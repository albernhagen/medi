// The Areas page's comparison table (MEDI-318, docs/product/redesign.md, "Areas page"): its
// columns, how each sorts, the sort kept on the device, the lead sentence, each cell's words and the
// sub-rows of an area's other elevations (MEDI-637).
// Pure functions only: no React, no fetch, no clock. The numbers come from the glance (MEDI-293).
import { length, lengthRange } from "../../lib/units";
import type { ApiArea } from "./areas";
import { elevationsOf, feetText, savedDefaultIndex } from "./elevations";
import type {
  ApiBandDangers,
  ApiGlance,
  ApiGlanceElevation,
  ApiSnowRange,
  GlanceResult,
} from "./glance";

export const SORT_KEYS = [
  "area",
  "danger",
  "last24h",
  "snowpack",
  "next24h",
  "next3d",
  "next7d",
] as const;
export type SortKey = (typeof SORT_KEYS)[number];
export type SortDirection = "ascending" | "descending";
export interface AreaSort {
  key: SortKey;
  direction: SortDirection;
}

/**
 * The column groups a narrow table switches between. The Area column always shows, and holds the
 * danger there, so danger needs no group (MEDI-637).
 */
export const COLUMN_GROUPS = ["snow", "snowpack"] as const;
export type ColumnGroup = (typeof COLUMN_GROUPS)[number];
export const GROUP_LABELS: Record<ColumnGroup, string> = { snow: "Snow", snowpack: "Snowpack" };

export interface Column {
  key: SortKey;
  label: string;
  /** "area" shows in every group, "safety" only in a table wide enough for every column. */
  group: ColumnGroup | "area" | "safety";
  /** The direction a first press sorts in: names A to Z, numbers most first. */
  first: SortDirection;
}

export const COLUMNS: readonly Column[] = [
  { key: "area", label: "Area", group: "area", first: "ascending" },
  { key: "danger", label: "Danger today, tomorrow", group: "safety", first: "descending" },
  { key: "last24h", label: "Last 24 h", group: "snow", first: "descending" },
  // Its own group on a phone, so the Snow group doesn't get a fifth column (MEDI-475).
  { key: "snowpack", label: "Snowpack", group: "snowpack", first: "descending" },
  { key: "next24h", label: "Next 24 h", group: "snow", first: "descending" },
  { key: "next3d", label: "3 days", group: "snow", first: "descending" },
  { key: "next7d", label: "7 days", group: "snow", first: "descending" },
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

const SNOW_WINDOWS = ["next24h", "next3d", "next7d"] as const;
export type SnowWindow = (typeof SNOW_WINDOWS)[number];

const isSnowWindow = (key: SortKey): key is SnowWindow =>
  (SNOW_WINDOWS as readonly SortKey[]).includes(key);

/** The window's snow at the area's default elevation, only when the weather answered. */
export function windowOf(glance: ApiGlance, key: SnowWindow): ApiSnowRange | null {
  return glance.weather.status === "ok" ? glance.weather[key] : null;
}

/**
 * What a row sorts by in a column, or null when it has no value there (loading, failed or no
 * data). Snow sorts by the models' average at the area's default elevation; danger by today, then
 * tomorrow, or by tomorrow alone when today has no rating (an evening forecast).
 */
export function sortValue(row: CompareRow, key: SortKey): number | string | null {
  if (key === "area") return row.area.name.toLocaleLowerCase("en-US");
  const glance = glanceOf(row);
  if (!glance) return null;
  switch (key) {
    case "danger": {
      const today = highestDanger(glance.avalanche.today);
      const tomorrow = highestDanger(glance.avalanche.tomorrow);
      const first = today ?? tomorrow;
      return first === null ? null : first + (tomorrow ?? 0) / 10;
    }
    case "last24h":
      return glance.station?.newSnow24hInches ?? null;
    case "snowpack":
      return glance.snowpack?.percentOfNormal ?? null;
    default:
      return windowOf(glance, key)?.average ?? null;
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

/** The part of the browser's storage the table uses, so tests can pass a fake. */
export type TableStore = Pick<Storage, "getItem" | "setItem">;

/** The saved sort, or null when the device holds none, it is not one this page knows, or storage throws. */
export function readSort(store: TableStore | null): AreaSort | null {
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
export function writeSort(store: TableStore | null, sort: AreaSort): void {
  try {
    store?.setItem(SORT_STORAGE_KEY, JSON.stringify(sort));
  } catch {
    // Nothing to do: the sort stays as chosen on this page.
  }
}

/** The tab's session storage key holding the ids of the areas whose other elevations are open. */
export const OPEN_STORAGE_KEY = "medi.areasOpen";

/** The areas left open in this tab, or none when storage holds nothing readable or throws. */
export function readOpenAreas(store: TableStore | null): string[] {
  try {
    const ids: unknown = JSON.parse(store?.getItem(OPEN_STORAGE_KEY) ?? "[]");
    return Array.isArray(ids) ? ids.filter((id): id is string => typeof id === "string") : [];
  } catch {
    return [];
  }
}

/** Keeps the open areas for this tab; when storage is missing or throws, they last until the page closes. */
export function writeOpenAreas(store: TableStore | null, ids: readonly string[]): void {
  try {
    store?.setItem(OPEN_STORAGE_KEY, JSON.stringify(ids));
  } catch {
    // Nothing to do: the rows stay as they are on this page.
  }
}

/** The open areas after pressing an area's button: opened when it was closed, closed when open. */
export function toggleOpen(ids: readonly string[], id: string): string[] {
  return ids.includes(id) ? ids.filter((open) => open !== id) : [...ids, id];
}

/** One decimal, for measured snow and water: "1.4″". */
const TENTHS = { rounding: "tenths" } as const;

/** "A", "A and B", "A, B and C". */
function listNames(names: readonly string[]): string {
  if (names.length <= 1) return names[0] ?? "";
  return `${names.slice(0, -1).join(", ")} and ${names.at(-1)}`;
}

/** Snow under 0.05 in rounds to 0: no snow to name. */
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
    .filter(({ week }) => week.average >= SNOW_TO_NAME)
    .sort((a, b) => b.week.average - a.week.average)
    .slice(0, 2);
  let snow: string | null = null;
  if (snowiest.length > 0) {
    const named = snowiest.map(({ name, week }) => `${name} (${length(week.average)})`);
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

/** A forecast snow cell with numbers; a cell without any is a string, its words or a dash. */
export interface SnowCell {
  /** The models' average: "6″", "0.4″" under an inch. */
  average: string;
  /** The 25% to 75% range, "4–8″", or null when the API's was missing. */
  likely: string | null;
  modelsSplit: boolean;
}

/** One window's cell at one elevation: its average and likely range, or a dash, never 0, for none. */
export function snowCell(range: ApiSnowRange | null): SnowCell | string {
  if (!range) return "–";
  return {
    average: length(range.average),
    likely: range.likely && lengthRange(range.likely.low, range.likely.high),
    modelsSplit: range.modelsSplit,
  };
}

/** The main row's snow cell, at the area's default elevation, or why the weather has no numbers. */
export function mainSnowCell(glance: ApiGlance, key: SnowWindow): SnowCell | string {
  return weatherProblem(glance) ?? snowCell(windowOf(glance, key));
}

/** A pin's 7-day snow, the same number as the table's 7-day cell, or "" while there is none to show. */
export function pinSnowText(result: GlanceResult | undefined): string {
  const week = result?.ok ? windowOf(result.glance, "next7d") : null;
  return week ? length(week.average) : "";
}

/** The place in the glance's elevations of the default, which the main row shows (MEDI-652). */
function defaultIndex(elevations: readonly ApiGlanceElevation[]): number {
  return Math.max(
    0,
    elevations.findIndex((e) => e.default),
  );
}

/**
 * The elevations an area follows besides its default, or none when the weather has no numbers at
 * any of them: then the row has no button and no sub-rows.
 */
export function otherElevations(glance: ApiGlance | null): ApiGlanceElevation[] {
  if (!glance || glance.weather.status !== "ok") return [];
  const elevations = glance.elevations ?? [];
  if (!elevations.some((e) => SNOW_WINDOWS.some((key) => e[key]))) return [];
  const main = defaultIndex(elevations);
  return elevations.filter((_, i) => i !== main);
}

/** The disclosure button's words: "1 more elevation", "2 more elevations". */
export function moreElevationsText(count: number): string {
  return `${count} more elevation${count === 1 ? "" : "s"}`;
}

/** What a sub-row says in a column that doesn't vary by elevation. */
export const SAME = "same";

/** One of an area's other elevations as a table row under the area's main row. */
export interface SubRow {
  /** "Ski line, 12,500 ft". */
  heading: string;
  /** One cell for each column after Area, in the table's order. */
  cells: { column: Column; cell: SnowCell | string }[];
  /** The 7-day window, for the bar. */
  week: ApiSnowRange | null;
}

/** The rows to show under an area's main row: one per other elevation. */
export function subRows(glance: ApiGlance | null): SubRow[] {
  return otherElevations(glance).map((e) => ({
    heading: elevationText(e),
    cells: COLUMNS.slice(1).map((column) => ({
      column,
      cell: isSnowWindow(column.key) ? snowCell(e[column.key]) : SAME,
    })),
    week: e.next7d,
  }));
}

/** The end of every 7-day bar's scale: the most likely snow at any elevation of any loaded area. */
export function weekScale(rows: readonly CompareRow[]): number {
  const highs = rows.flatMap((row) => {
    const glance = glanceOf(row);
    if (!glance) return [];
    return [windowOf(glance, "next7d"), ...otherElevations(glance).map((e) => e.next7d)].map(
      (week) => week?.likely?.high ?? 0,
    );
  });
  return Math.max(0, ...highs);
}

/** The Last 24 h cell: the nearest SNOTEL station's measured new snow, or a dash. */
export function measuredSnowText(glance: ApiGlance): string {
  const measured = glance.station?.newSnow24hInches;
  return measured == null ? "–" : length(measured, TENTHS);
}

/** The Snowpack cell's three lines. */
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

/** What the Snowpack cell says with no snowpack (MEDI-816); a dash when the API didn't say why. */
const NO_SNOWPACK = {
  no_station: "No station within 50 miles",
  failed: ROW_FAILED_MESSAGE,
  ok: "–",
};

/**
 * The Snowpack cell: percent of normal, the water and the station, or the words for why there is
 * none. Never a danger colour: a low snowpack isn't a rating (design.md, Avalanche danger).
 */
export function snowpackCell(glance: ApiGlance): SnowpackCell | string {
  const snowpack = glance.snowpack;
  if (!snowpack) return NO_SNOWPACK[glance.snowpackStatus ?? "ok"];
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

/**
 * The name a user gave an elevation, or "": the API's own label "Place" and one that only repeats
 * the feet ("12,518 ft") aren't names.
 */
function elevationName({ label, feet }: { label: string; feet: number }): string {
  const name = label.trim();
  const height = /^([\d,]+)\s*(?:ft|feet)?\.?$/i.exec(name)?.[1]?.replaceAll(",", "");
  return name === "Place" || Number(height) === Math.round(feet) ? "" : name;
}

/** "Ski line, 12,500 ft", or "12,500 ft" with no name. */
function elevationText(elevation: { label: string; feet: number }): string {
  return [elevationName(elevation), feetText(elevation.feet)].filter(Boolean).join(", ");
}

/**
 * The Area cell's quiet line: the default elevation with its name when it has one, then the
 * avalanche center, "Pass, 11,018 ft, CAIC". While the glance loads, or when it has no elevations,
 * the default saved with the area. An elevation that isn't known is left out, never 0 ft.
 */
export function areaFacts(area: ApiArea, glance: ApiGlance | null): string {
  const read = glance?.elevations ?? [];
  const index = read.length > 0 ? defaultIndex(read) : savedDefaultIndex(area);
  const main = (read.length > 0 ? read : elevationsOf(area))[index];
  // The place's own elevation is the glance's own number for the point, when it has one.
  const feet = (index === 0 ? glance?.elevationFeet : null) ?? main?.feet ?? 0;
  const elevation = feet >= 1 ? elevationText({ label: main?.label ?? "", feet }) : "";
  return [elevation, glance?.avalanche.centerShortName.trim()].filter(Boolean).join(", ");
}

/** Whether either day has a rating, so the row names both days' danger with a number and a word. */
export function hasRatedDay({ today, tomorrow }: ApiGlance["avalanche"]): boolean {
  return highestDanger(today) !== null || highestDanger(tomorrow) !== null;
}

/** The level of the row's colour band, or null: a colour never shows without its number and word. */
export function bandLevel(glance: ApiGlance): number | null {
  return hasRatedDay(glance.avalanche) ? (glance.rowDanger ?? null) : null;
}

/** High on the danger scale. */
const HIGH_DANGER = 4;

/**
 * Why the area is good snow, or null. The API sends no reason at High or Extreme danger; the row
 * checks again, so a wrong answer can never show the tag beside such a rating or a warning.
 */
export function goodSnowReason(glance: ApiGlance): string | null {
  const { avalanche } = glance;
  const levels = [
    glance.rowDanger,
    avalanche.level,
    highestDanger(avalanche.today),
    highestDanger(avalanche.tomorrow),
  ];
  if (avalanche.warning || levels.some((level) => (level ?? 0) >= HIGH_DANGER)) return null;
  return glance.goodSnow?.reason ?? null;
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
