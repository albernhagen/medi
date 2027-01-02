// The Areas page's comparison table (MEDI-318, docs/product/redesign.md, "Areas page"): its
// columns, how each sorts, the sort kept on the device, the lead sentence, each cell's words (the
// weather and wind of three days too, MEDI-641) and the sub-rows of an area's other elevations
// (MEDI-637).
// Pure functions only: no React, no fetch, no clock. The numbers come from the glance (MEDI-293) in
// inches, °F, mph, feet and miles: the sort uses them as they are, and only the words follow `units`
// (MEDI-899).
import {
  distance,
  elevationUnit,
  length,
  lengthRange,
  metresToFeet,
  speed,
  speedRange,
  speedUnit,
  spokenLengths,
  spokenTemperature,
  temperature,
  temperatureRange,
  UNIT_SYSTEM,
  type UnitSystem,
} from "../../lib/units";
import { compassWord } from "../forecast/chart-geometry";
import { dayName } from "../forecast/forecast";
import { RADIUS_MILES } from "../forecast/recent-avalanches";
import { clockWords } from "../forecast/stake";
import type { ApiArea } from "./areas";
import { elevationName, elevationsOf, feetText, savedDefaultIndex } from "./elevations";
import type {
  ApiBandDangers,
  ApiGlance,
  ApiGlanceDay,
  ApiGlanceElevation,
  ApiLikelyRange,
  ApiSnowRange,
  GlanceResult,
} from "./glance";

export const SORT_KEYS = [
  "area",
  "danger",
  "recentSlides",
  "last24h",
  "snowpack",
  "next24h",
  "next3d",
  "next7d",
  "next14d",
  "highToday",
  "highTomorrow",
  "highDayAfter",
  "freezingToday",
  "gustToday",
  "gustTomorrow",
  "gustDayAfter",
] as const;
export type SortKey = (typeof SORT_KEYS)[number];
export type SortDirection = "ascending" | "descending";
export interface AreaSort {
  key: SortKey;
  direction: SortDirection;
}

/** The column groups the buttons above the table choose between, in their order (MEDI-641). */
export const COLUMN_GROUPS = ["snow", "safety", "weather", "wind", "snowpack"] as const;
export type ColumnGroup = (typeof COLUMN_GROUPS)[number];
export const GROUP_LABELS: Record<ColumnGroup, string> = {
  snow: "Snow",
  safety: "Safety",
  weather: "Weather",
  wind: "Wind",
  snowpack: "Snowpack",
};

export interface Column {
  key: SortKey;
  label: string;
  /** "area" shows in every group. */
  group: ColumnGroup | "area";
  /** The direction a first press sorts in: names A to Z, numbers most first. */
  first: SortDirection;
  /** The place of its day in the glance's `days`, for a weather or wind column. */
  day?: 0 | 1 | 2;
}

/** The third day's heading until a row names its weekday. */
const DAY_AFTER = "In 2 days";

export const COLUMNS: readonly Column[] = [
  { key: "area", label: "Area", group: "area", first: "ascending" },
  { key: "danger", label: "Danger today, tomorrow", group: "safety", first: "descending" },
  { key: "recentSlides", label: "Recent slides", group: "safety", first: "descending" },
  { key: "last24h", label: "Last 24 h", group: "snow", first: "descending" },
  // Its own group on a phone, so the Snow group doesn't get a sixth column (MEDI-475).
  { key: "snowpack", label: "Snowpack", group: "snowpack", first: "descending" },
  { key: "next24h", label: "Next 24 h", group: "snow", first: "descending" },
  { key: "next3d", label: "3 days", group: "snow", first: "descending" },
  { key: "next7d", label: "7 days", group: "snow", first: "descending" },
  { key: "next14d", label: "14 days", group: "snow", first: "descending" },
  { key: "highToday", label: "Today", group: "weather", first: "descending", day: 0 },
  { key: "highTomorrow", label: "Tomorrow", group: "weather", first: "descending", day: 1 },
  { key: "highDayAfter", label: DAY_AFTER, group: "weather", first: "descending", day: 2 },
  { key: "freezingToday", label: "Freezing level", group: "weather", first: "descending", day: 0 },
  { key: "gustToday", label: "Today", group: "wind", first: "descending", day: 0 },
  { key: "gustTomorrow", label: "Tomorrow", group: "wind", first: "descending", day: 1 },
  { key: "gustDayAfter", label: DAY_AFTER, group: "wind", first: "descending", day: 2 },
];

export const columnOf = (key: SortKey): Column => COLUMNS.find((c) => c.key === key)!;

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

/**
 * A column's heading. The third day is named by its weekday, "Sat", once a row has loaded, unless the
 * areas' clocks are on different dates.
 */
export function columnLabel(column: Column, rows: readonly CompareRow[]): string {
  if (column.day !== 2) return column.label;
  const dates = new Set(rows.flatMap((row) => glanceOf(row)?.weather.days[2]?.date || []));
  const [date] = dates;
  return date && dates.size === 1 ? dayName(date).slice(0, 3) : column.label;
}

/** The group's name a column's heading needs with it, since Weather and Wind both have a "Today"; else null. */
export function headingGroup(column: Column): string | null {
  if (column.group !== "weather" && column.group !== "wind") return null;
  return column.key === "freezingToday" ? null : GROUP_LABELS[column.group];
}

/** What the table is sorted by, in words for its caption: "High temperature, Tomorrow". */
export function sortedByText(column: Column, rows: readonly CompareRow[]): string {
  const label = columnLabel(column, rows);
  if (headingGroup(column) === null) return label;
  return `${column.group === "wind" ? "Peak gust" : "High temperature"}, ${label}`;
}

/** The highest rated band of a day, or null when no band has a rating on the scale. */
export function highestDanger(day: ApiBandDangers | null): number | null {
  if (!day) return null;
  const levels = [day.above, day.near, day.below].filter(
    (l): l is number => l !== null && Number.isInteger(l) && l >= 1 && l <= 5,
  );
  return levels.length > 0 ? Math.max(...levels) : null;
}

const SNOW_WINDOWS = ["next24h", "next3d", "next7d", "next14d"] as const;
export type SnowWindow = (typeof SNOW_WINDOWS)[number];

const isSnowWindow = (key: SortKey): key is SnowWindow =>
  (SNOW_WINDOWS as readonly SortKey[]).includes(key);

/** The window's snow at the area's default elevation, only when the weather answered. */
export function windowOf(glance: ApiGlance, key: SnowWindow): ApiSnowRange | null {
  return (glance.weather.status === "ok" && glance.weather[key]) || null;
}

/** The day a weather or wind column is for, only when the weather answered. */
function dayOf(glance: ApiGlance, column: Column): ApiGlanceDay | null {
  if (column.day === undefined || glance.weather.status !== "ok") return null;
  return glance.weather.days[column.day] ?? null;
}

/**
 * What a row sorts by in a column, or null when it has no value there (loading, failed or no
 * data). Snow sorts by the models' average at the area's default elevation, and so do the days' high
 * temperature, peak gust and freezing level; danger by today, then tomorrow, or by tomorrow alone
 * when today has no rating (an evening forecast).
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
    case "recentSlides":
      return glance.recentAvalanches?.count ?? null;
    case "last24h":
      return glance.station?.newSnow24hInches ?? null;
    case "snowpack":
      return glance.snowpack?.percentOfNormal ?? null;
    case "next24h":
    case "next3d":
    case "next7d":
    case "next14d":
      return windowOf(glance, key)?.average ?? null;
    default: {
      const column = columnOf(key);
      const day = dayOf(glance, column);
      if (key === "freezingToday") return day?.freezingFt?.average ?? null;
      return (column.group === "wind" ? day?.gust : day?.highF)?.average ?? null;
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
  return { key, direction: columnOf(key).first };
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
export function leadSentence(
  rows: readonly CompareRow[],
  units: UnitSystem = UNIT_SYSTEM,
): string | null {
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
    const named = snowiest.map(
      ({ name, week }) => `${name} (${length(week.average, { system: units })})`,
    );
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
  /** The models' average: "6″", "0.4″" under an inch, or "15 cm". */
  average: string;
  /** The 25% to 75% range, "4–8″", or null when the API's was missing. */
  likely: string | null;
  modelsSplit: boolean;
  /** "3 models", only on the 14-day cell, which rests on fewer than the others. */
  models?: string;
}

/** One window's cell at one elevation: its average and likely range, or a dash, never 0, for none. */
export function snowCell(
  range: ApiSnowRange | null | undefined,
  units: UnitSystem = UNIT_SYSTEM,
): SnowCell | string {
  if (!range) return "–";
  const system = { system: units };
  return {
    average: length(range.average, system),
    likely: range.likely && lengthRange(range.likely.low, range.likely.high, system),
    modelsSplit: range.modelsSplit,
    ...(range.models === undefined ? {} : { models: `${range.models} models` }),
  };
}

/** The main row's snow cell, at the area's default elevation, or why the weather has no numbers. */
export function mainSnowCell(
  glance: ApiGlance,
  key: SnowWindow,
  units: UnitSystem = UNIT_SYSTEM,
): SnowCell | string {
  return weatherProblem(glance) ?? snowCell(windowOf(glance, key), units);
}

/** One line of a weather or wind cell. */
export interface CellLine {
  /** What shows. A line may break between the parts, never inside one. */
  parts: readonly string[];
  /** What a screen reader hears instead: the units and "to" in words. */
  spoken: string;
  /** "main" is the cell's main number; "quiet" is quiet text. */
  look: "main" | "plain" | "quiet";
}

const line = (look: CellLine["look"], parts: readonly string[], spoken?: string): CellLine => ({
  parts,
  spoken: spokenLengths(spoken ?? parts.join(" ")),
  look,
});

/** A dash, never 0, with words for screen readers saying what is missing. */
const missing = (spoken: string): CellLine => line("quiet", ["–"], spoken);

/** The words a screen reader hears for a range: "19 to 23". */
const spokenRange = (text: string): string => text.replace("–", " to ");

/**
 * "-16° / -24°" and "-20 to -13°" as a line's parts. In metric both ends are often below zero, too wide
 * for a phone's column, so the second may go under the first.
 */
const degreeParts = (text: string, units: UnitSystem): string[] =>
  units === "metric" ? text.split(/(?<= to| \/) /) : [text];

/** One day's weather: the sky, the high and low, and the high's likely range; a dash for each missing. */
export function weatherLines(
  day: ApiGlanceDay | null,
  units: UnitSystem = UNIT_SYSTEM,
): CellLine[] {
  const { sky = null, highF = null, lowF = null } = day ?? {};
  if (!sky && !highF && !lowF) return [missing("no data")];
  const lines = [sky ? line("plain", sky.split(" ")) : missing("no sky data")];
  if (!highF && !lowF) return [...lines, missing("no high or low data")];
  const degrees = (range: ApiLikelyRange | null) =>
    range ? temperature(range.average, units) : "–";
  const spoken = (name: string, range: ApiLikelyRange | null) =>
    range ? `${name} ${spokenTemperature(degrees(range), units)}` : `no ${name} data`;
  lines.push(
    line(
      "main",
      degreeParts(`${degrees(highF)} / ${degrees(lowF)}`, units),
      `${spoken("high", highF)}, ${spoken("low", lowF)}`,
    ),
  );
  if (highF?.likely) {
    const likely = temperatureRange(highF.likely.low, highF.likely.high, units);
    lines.push(
      line(
        "quiet",
        ["high likely", ...degreeParts(likely, units)],
        `high likely ${spokenTemperature(likely, units)}`,
      ),
    );
  }
  return lines;
}

/** "NW" for 315°: the letters of the eight compass points' words. */
const compassLetters = (degrees: number): string =>
  compassWord(degrees).replace(/north|south|east|west/g, (word) => word[0]!.toUpperCase());

/** One day's wind: the peak gust with where from and when, its likely range, and the average wind. */
export function windLines(day: ApiGlanceDay | null, units: UnitSystem = UNIT_SYSTEM): CellLine[] {
  const { gust = null, windMph = null } = day ?? {};
  if (!gust && !windMph) return [missing("no data")];
  const lines: CellLine[] = [];
  if (gust) {
    const { windFromDeg: from, peakHour } = gust;
    const peak = `gusts ${speed(gust.average, units)}`;
    const when = peakHour === null ? null : clockWords(peakHour);
    const details = [from === null ? null : compassLetters(from), when].filter(Boolean).join(", ");
    const spoken = [from === null ? peak : `${peak} from the ${compassWord(from)}`, when];
    lines.push(line("main", details ? [peak, details] : [peak], spoken.filter(Boolean).join(", ")));
    if (gust.likely) {
      const likely = speedRange(gust.likely.low, gust.likely.high, units);
      const spokenLikely = `likely ${spokenRange(likely)} ${speedUnit(units)}`;
      lines.push(line("quiet", ["likely", likely], spokenLikely));
    }
  } else lines.push(missing("no gust data"));
  lines.push(
    windMph ? line("quiet", ["wind", speed(windMph.average, units)]) : missing("no wind data"),
  );
  return lines;
}

/** Today's highest daytime freezing level over its likely range, to the nearest 100 ft or 50 m. */
export function freezingLines(
  level: ApiLikelyRange | null,
  units: UnitSystem = UNIT_SYSTEM,
): CellLine[] {
  if (!level) return [missing("no data")];
  const step = units === "metric" ? metresToFeet(50) : 100;
  const height = (feet: number) => feetText(Math.round(feet / step) * step, units);
  const lines = [line("main", [height(level.average)])];
  if (level.likely) {
    const ends = new Set(
      [level.likely.low, level.likely.high].map((feet) => height(feet).split(" ")[0]),
    );
    const likely = [...ends].join("–");
    const spokenLikely = `likely ${spokenRange(likely)} ${elevationUnit(units)}`;
    lines.push(line("quiet", ["likely", likely], spokenLikely));
  }
  return lines;
}

/** A main row's cell in a weather or wind column, or why the weather has no numbers. */
export function dayCell(
  glance: ApiGlance,
  column: Column,
  units: UnitSystem = UNIT_SYSTEM,
): CellLine[] {
  const problem = weatherProblem(glance);
  if (problem) return [problem === "–" ? missing("no data") : line("plain", [problem])];
  const day = dayOf(glance, column);
  if (column.key === "freezingToday") return freezingLines(day?.freezingFt ?? null, units);
  return column.group === "wind" ? windLines(day, units) : weatherLines(day, units);
}

/** What the Recent slides column counts: its heading's help, and the note under the table. */
export const recentSlidesHelp = (units: UnitSystem = UNIT_SYSTEM): string =>
  `Avalanches reported within ${distance(RADIUS_MILES, units)} in the last 7 days. No reports does not mean none happened.`;

/**
 * The Recent slides cell: "6, up to 2.5", or a dash when none were reported. It never says 0, which would
 * read as none happened.
 */
export function recentSlidesLines({ recentAvalanches: recent }: ApiGlance): CellLine[] {
  if (!recent) return [line("quiet", [ROW_FAILED_MESSAGE])];
  const { count, largestSize } = recent;
  if (count === 0) return [missing("none reported")];
  const spoken = `${count} reported`;
  return largestSize === null
    ? [line("plain", [`${count}`], spoken)]
    : [
        line(
          "plain",
          [`${count},`, `up to ${largestSize}`],
          `${spoken}, up to size ${largestSize}`,
        ),
      ];
}

/** One credit per source of the loaded rows' avalanche reports, in the order they first appear. */
export function recentSlidesSources(rows: readonly CompareRow[]): { name: string; url: string }[] {
  const all = rows.flatMap((row) => glanceOf(row)?.recentAvalanches?.sources ?? []);
  return [...new Map(all.map((source) => [source.name, source])).values()];
}

/** A pin's 7-day snow, the same number as the table's 7-day cell, or "" while there is none to show. */
export function pinSnowText(
  result: GlanceResult | undefined,
  units: UnitSystem = UNIT_SYSTEM,
): string {
  const week = result?.ok ? windowOf(result.glance, "next7d") : null;
  return week ? length(week.average, { system: units }) : "";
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
  cells: { column: Column; cell: SnowCell | CellLine[] | string }[];
  /** The 7-day window, for the bar. */
  week: ApiSnowRange | null;
}

/**
 * A sub-row's cell. The API works out the days' temperatures and sky at the default elevation only, so
 * those are a dash here; wind and the freezing level are the same at every elevation.
 */
function subCell(
  elevation: ApiGlanceElevation,
  column: Column,
  units: UnitSystem,
): SubRow["cells"][number]["cell"] {
  if (isSnowWindow(column.key)) return snowCell(elevation[column.key], units);
  const varies = column.group === "weather" && column.key !== "freezingToday";
  return varies ? [missing("not worked out for this elevation")] : SAME;
}

/** The rows to show under an area's main row: one per other elevation. */
export function subRows(glance: ApiGlance | null, units: UnitSystem = UNIT_SYSTEM): SubRow[] {
  return otherElevations(glance).map((e) => ({
    heading: elevationText(e, units),
    cells: COLUMNS.slice(1).map((column) => ({ column, cell: subCell(e, column, units) })),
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
export function measuredSnowText(glance: ApiGlance, units: UnitSystem = UNIT_SYSTEM): string {
  const measured = glance.station?.newSnow24hInches;
  return measured == null ? "–" : length(measured, { ...TENTHS, system: units });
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

/** A station's distance: one decimal under 10 ("0.5 mi", "4.2 mi"), whole from there ("23 mi", "37 km"). */
function milesText(miles: number, units: UnitSystem): string {
  if (units === "metric") return distance(miles, units);
  return miles >= 10 ? `${Math.round(miles)} mi` : `${Number(miles.toFixed(1))} mi`;
}

/** What the Snowpack cell says with no snowpack (MEDI-816); a dash when the API didn't say why. */
const noSnowpack = (units: UnitSystem) => ({
  no_station: `No station within ${distance(50, units)}`,
  failed: ROW_FAILED_MESSAGE,
  ok: "–",
});

/**
 * The Snowpack cell: percent of normal, the water and the station, or the words for why there is
 * none. Never a danger colour: a low snowpack isn't a rating (design.md, Avalanche danger).
 */
export function snowpackCell(
  glance: ApiGlance,
  units: UnitSystem = UNIT_SYSTEM,
): SnowpackCell | string {
  const snowpack = glance.snowpack;
  if (!snowpack) return noSnowpack(units)[glance.snowpackStatus ?? "ok"];
  const percent =
    snowpack.percentOfNormal !== null
      ? `${snowpack.percentOfNormal}% of normal`
      : snowpack.percentReason === "too_early"
        ? "Too early to compare"
        : "–";
  return {
    percent,
    compared: snowpack.percentOfNormal !== null,
    water: `${length(snowpack.waterInches, { ...TENTHS, kind: "water", system: units })} water`,
    station: `${snowpack.stationName}, ${milesText(snowpack.distanceMiles, units)}`,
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

/** "Ski line, 12,500 ft", or "12,500 ft" with no name. */
function elevationText(elevation: { label: string; feet: number }, units: UnitSystem): string {
  return [elevationName(elevation, units), feetText(elevation.feet, units)]
    .filter(Boolean)
    .join(", ");
}

/**
 * The Area cell's quiet line: the default elevation with its name when it has one, then the
 * avalanche center, "Pass, 11,018 ft, CAIC". While the glance loads, or when it has no elevations,
 * the default saved with the area. An elevation that isn't known is left out, never 0 ft.
 */
export function areaFacts(
  area: ApiArea,
  glance: ApiGlance | null,
  units: UnitSystem = UNIT_SYSTEM,
): string {
  const read = glance?.elevations ?? [];
  const index = read.length > 0 ? defaultIndex(read) : savedDefaultIndex(area);
  const main = (read.length > 0 ? read : elevationsOf(area))[index];
  // The place's own elevation is the glance's own number for the point, when it has one.
  const feet = (index === 0 ? glance?.elevationFeet : null) ?? main?.feet ?? 0;
  const elevation = feet >= 1 ? elevationText({ label: main?.label ?? "", feet }, units) : "";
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
 * Why the area is good snow, "9″ of dry snow by Friday, light wind", or null. The API sends no good snow
 * at High or Extreme danger; the row checks again, so a wrong answer can never show the tag beside such
 * a rating or a warning.
 */
export function goodSnowReason(glance: ApiGlance, units: UnitSystem = UNIT_SYSTEM): string | null {
  const { avalanche, goodSnow } = glance;
  const levels = [
    glance.rowDanger,
    avalanche.level,
    highestDanger(avalanche.today),
    highestDanger(avalanche.tomorrow),
  ];
  if (avalanche.warning || levels.some((level) => (level ?? 0) >= HIGH_DANGER)) return null;
  if (!goodSnow) return null;
  const snow = length(goodSnow.averageInches, { system: units });
  return `${snow} of dry snow by ${goodSnow.lastDay}, light wind`;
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
