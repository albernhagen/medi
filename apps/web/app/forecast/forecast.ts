// Domain for the forecast screen: turns the API's GET /weather/forecast answer into what the page
// draws (MEDI-88; first built on a sample by MEDI-54). Pure functions only: no React, no fetch, no
// clock. The page passes the time to judge age and expiry against, so tests stay fixed.

import { parseCoordinates, type Coordinates, type LookupInput } from "../../lib/coordinates";

export type ModelKey = "nbm" | "ecmwf" | "gem" | "gfs" | "other";

export interface ModelInfo {
  /** The API's model id, such as "NcepNbmConus". */
  id: string;
  name: string;
  /** Colour group from design.md: the four named models, or "other" (range shading only). */
  key: ModelKey;
}

/** The four models design.md names and colours, by the API's model id. Every other model is "other". */
const NAMED_MODELS: Record<string, ModelKey> = {
  NcepNbmConus: "nbm",
  EcmwIfs: "ecmwf",
  GemSeamless: "gem",
  GfsSeamless: "gfs",
};

export function modelKey(id: string): ModelKey {
  return NAMED_MODELS[id] ?? "other";
}

export type Value = number | null;

// --- The API's answer (GET /weather/forecast), only the fields the page uses ---

export interface ApiHourlyModel {
  model: string;
  temperature: Value[];
  precipitation: Value[];
  rain: Value[];
  showers: Value[];
  snowfall: Value[];
  windSpeed: Value[];
  windGust: Value[];
  windDirection: Value[];
}

export interface ApiDailyModel {
  model: string;
  /** True when the model has values for only some of the day's hours: its total is too low. */
  partial: boolean[];
  snowfall: Value[];
}

export interface ApiForecast {
  point: {
    latitude: number;
    longitude: number;
    /** Feet. */
    elevation: number;
    name: string;
    county: string;
    state: string;
    country: string;
    countryCode: string;
    /** IANA time zone, such as "America/Denver". */
    timeZone: string;
  };
  /** The models with data, in the order design.md draws them. */
  models: { id: string; name: string; primary: boolean }[];
  /** Times are local to the point with their offset, such as "2026-02-19T00:00:00-07:00". */
  hourly: { times: string[]; models: ApiHourlyModel[] };
  /** Dates are local to the point, such as "2026-02-19". */
  daily: { dates: string[]; models: ApiDailyModel[] };
  /** When the data came from Open-Meteo (ISO, UTC), or null when the API didn't say. */
  fetchedAt: string | null;
  source: { name: string; url: string; licence: string; licenceUrl: string };
}

// Why the forecast didn't come back. "not_covered": outside the US and Canada, nothing is broken.
// "daily_limit": the API has used its Open-Meteo calls for the day. "unavailable": anything else.
export type ForecastFailure = "not_covered" | "daily_limit" | "unavailable";

export type ForecastResult =
  { ok: true; forecast: ApiForecast } | { ok: false; failure: ForecastFailure };

/** Port: where the forecast for a point comes from. lib/medi-api-client.ts is the adapter. */
export interface WeatherForecastSource {
  getWeatherForecast(coordinates: Coordinates): Promise<ForecastResult>;
}

export type ForecastState =
  | { status: "form"; input: LookupInput; errors: { latitude?: string; longitude?: string } }
  | { status: "failed"; input: LookupInput; failure: ForecastFailure }
  | { status: "ready"; input: LookupInput; forecast: ApiForecast };

/**
 * What /forecast shows for the typed point: the form when there is no point or it doesn't parse
 * (the API is not called), else the forecast or why it didn't come back.
 */
export async function lookUpForecast(
  input: LookupInput,
  source: WeatherForecastSource,
): Promise<ForecastState> {
  if (input.latitude.trim() === "" && input.longitude.trim() === "") {
    return { status: "form", input, errors: {} };
  }
  const parsed = parseCoordinates(input);
  if (!parsed.ok) return { status: "form", input, errors: parsed.errors };
  const result = await source.getWeatherForecast(parsed.coordinates);
  return result.ok
    ? { status: "ready", input, forecast: result.forecast }
    : { status: "failed", input, failure: result.failure };
}

// --- The API's GET /weather/discussion answer ---

export interface ApiDiscussion {
  /** The NWS office, such as "GJT". */
  officeId: string;
  productName: string;
  /** When the office issued it (ISO). */
  issuedAt: string;
  /** The whole product as NWS sent it, line breaks and spacing kept. */
  text: string;
  /** The original on forecast.weather.gov (https only). */
  url: string;
}

// "not_covered": NWS doesn't cover the point (Canada, elsewhere). "unavailable": anything else.
export type DiscussionFailure = "not_covered" | "unavailable";

export type DiscussionResult =
  { ok: true; discussion: ApiDiscussion } | { ok: false; failure: DiscussionFailure };

/** Port: where the NWS discussion for a point comes from. lib/medi-api-client.ts is the adapter. */
export interface ForecastDiscussionSource {
  getForecastDiscussion(coordinates: Coordinates): Promise<DiscussionResult>;
}

/**
 * The discussion for the typed point, or null when the point is missing or doesn't parse (the API
 * is not called). Asked for on its own, so the forecast and the discussion each show without the
 * other.
 */
export async function lookUpDiscussion(
  input: LookupInput,
  source: ForecastDiscussionSource,
): Promise<DiscussionResult | null> {
  const parsed = parseCoordinates(input);
  return parsed.ok ? source.getForecastDiscussion(parsed.coordinates) : null;
}

/**
 * Whether the page has a discussion section, and what it shows. A US forecast always has one (the
 * text, or why it didn't load). With no forecast, or no country for the point, the section shows
 * only when the text came back, since the page can't tell a US point from another. Elsewhere there
 * is none.
 */
export function discussionShown(
  forecast: ForecastState,
  discussion: DiscussionResult | null,
): "text" | "failure" | "none" {
  if (discussion?.ok) return "text";
  if (forecast.status !== "ready" || forecast.forecast.point.countryCode.toUpperCase() !== "US") {
    return "none";
  }
  return discussion?.failure === "not_covered" ? "none" : "failure";
}

// --- What the page draws ---

/** One model's values for one hour. `null` means missing, never zero. */
export interface ModelHour {
  temperature: Value;
  snowfall: Value;
  snowWater: Value;
  rainWater: Value;
  wind: Value;
  gust: Value;
  direction: Value;
}

export interface ModelSeries extends ModelInfo {
  hours: ModelHour[];
  /** Running snow total in inches; null from the first hour the model has no snowfall value. */
  snowTotal: Value[];
}

export interface Spread {
  low: number;
  middle: number;
  high: number;
}

export interface HourlyForecast {
  /** Local times as the API sends them, such as "2026-02-19T00:00:00-07:00". */
  times: string[];
  models: ModelSeries[];
  snowTotal: (Spread | null)[];
  temperature: (Spread | null)[];
  /** Middle of all models, in inches of water. */
  snowWater: Value[];
  rainWater: Value[];
  wind: Value[];
  gust: Value[];
  /** Degrees the wind blows from, averaged as a vector across models. */
  direction: Value[];
}

export interface SnowDay {
  date: string;
  dayName: string;
  /** Null when no model has a full day of data. */
  snow: Spread | null;
  /** Each model's total for the day; null when the API marks the day partial or has no total. */
  byModel: { model: ModelInfo; total: Value }[];
  highF: Value;
  lowF: Value;
}

function at(values: Value[] | undefined, i: number): Value {
  const v = values?.[i];
  return typeof v === "number" ? v : null;
}

/** The models that came back, each with its colour group. */
export function modelInfos(forecast: ApiForecast): ModelInfo[] {
  return forecast.models.map((m) => ({ id: m.id, name: m.name, key: modelKey(m.id) }));
}

export function toModelSeries(forecast: ApiForecast): ModelSeries[] {
  const length = forecast.hourly.times.length;
  return modelInfos(forecast).map((model) => {
    const data = forecast.hourly.models.find((m) => m.model === model.id);
    const hours = Array.from({ length }, (_, i): ModelHour => {
      const p = at(data?.precipitation, i);
      const r = at(data?.rain, i);
      // Showers are rain too. A model that doesn't report showers adds nothing.
      const rainWater = p === null || r === null ? null : r + (at(data?.showers, i) ?? 0);
      const snowWater = p === null || rainWater === null ? null : Math.max(0, p - rainWater);
      return {
        temperature: at(data?.temperature, i),
        snowfall: at(data?.snowfall, i),
        snowWater,
        rainWater,
        wind: at(data?.windSpeed, i),
        gust: at(data?.windGust, i),
        direction: at(data?.windDirection, i),
      };
    });
    let running: Value = 0;
    const snowTotal = hours.map((h) => {
      running = running === null || h.snowfall === null ? null : running + h.snowfall;
      return running;
    });
    return { ...model, hours, snowTotal };
  });
}

export function median(values: number[]): number {
  const sorted = [...values].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  return sorted.length % 2 === 1 ? sorted[mid]! : (sorted[mid - 1]! + sorted[mid]!) / 2;
}

/** Low, middle (median) and high of the values that are present; null when none are. */
export function spread(values: Value[]): Spread | null {
  const present = values.filter((v): v is number => v !== null);
  if (present.length === 0) return null;
  return { low: Math.min(...present), middle: median(present), high: Math.max(...present) };
}

/** Average of compass directions as unit vectors, so 350° and 10° give 0°, not 180°. */
export function meanDirection(degrees: Value[]): Value {
  const present = degrees.filter((v): v is number => v !== null);
  if (present.length === 0) return null;
  let x = 0;
  let y = 0;
  for (const d of present) {
    x += Math.sin((d * Math.PI) / 180);
    y += Math.cos((d * Math.PI) / 180);
  }
  if (Math.abs(x) < 1e-9 && Math.abs(y) < 1e-9) return null;
  return ((((Math.atan2(x, y) * 180) / Math.PI) % 360) + 360) % 360;
}

export function toHourly(forecast: ApiForecast): HourlyForecast {
  const models = toModelSeries(forecast);
  const times = forecast.hourly.times;
  const each = (i: number, pick: (h: ModelHour) => Value) => models.map((m) => pick(m.hours[i]!));
  const middle = (values: Value[]) => spread(values)?.middle ?? null;
  return {
    times,
    models,
    snowTotal: times.map((_, i) => spread(models.map((m) => m.snowTotal[i]!))),
    temperature: times.map((_, i) => spread(each(i, (h) => h.temperature))),
    snowWater: times.map((_, i) => middle(each(i, (h) => h.snowWater))),
    rainWater: times.map((_, i) => middle(each(i, (h) => h.rainWater))),
    wind: times.map((_, i) => middle(each(i, (h) => h.wind))),
    gust: times.map((_, i) => middle(each(i, (h) => h.gust))),
    direction: times.map((_, i) => meanDirection(each(i, (h) => h.direction))),
  };
}

/** The first `hours` hours of a forecast, every series cut to match. */
export function firstHours(hourly: HourlyForecast, hours: number): HourlyForecast {
  return {
    times: hourly.times.slice(0, hours),
    models: hourly.models.map((m) => ({
      ...m,
      hours: m.hours.slice(0, hours),
      snowTotal: m.snowTotal.slice(0, hours),
    })),
    snowTotal: hourly.snowTotal.slice(0, hours),
    temperature: hourly.temperature.slice(0, hours),
    snowWater: hourly.snowWater.slice(0, hours),
    rainWater: hourly.rainWater.slice(0, hours),
    wind: hourly.wind.slice(0, hours),
    gust: hourly.gust.slice(0, hours),
    direction: hourly.direction.slice(0, hours),
  };
}

/** How many of the first hours fall on the given dates: the hours up to the first one past them. */
export function hoursOn(times: string[], dates: string[]): number {
  const wanted = new Set(dates);
  const past = times.findIndex((t) => !wanted.has(t.slice(0, 10)));
  return past < 0 ? times.length : past;
}

const DAY_NAMES = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

/** "2026-02-20" is a Friday. Read in UTC so the server's time zone can't shift the day. */
export function dayName(date: string): string {
  return DAY_NAMES[new Date(`${date}T00:00:00Z`).getUTCDay()]!;
}

/**
 * One entry per date the API returned. Each model's total is the API's daily snowfall, or null
 * (a dash) when the API marks the day partial for that model: a partial sum is too low to show.
 * The high and low are the highest and lowest middle temperature of the day's hours.
 */
export function toSnowDays(forecast: ApiForecast, hourly: HourlyForecast): SnowDay[] {
  const models = modelInfos(forecast);
  return forecast.daily.dates.map((date, d) => {
    const byModel = models.map((model) => {
      const data = forecast.daily.models.find((m) => m.model === model.id);
      const total = data === undefined || data.partial[d] === true ? null : at(data.snowfall, d);
      return { model, total };
    });
    const middles = hourly.times
      .map((t, i) => (t.startsWith(date) ? hourly.temperature[i]?.middle : undefined))
      .filter((v): v is number => v !== undefined);
    return {
      date,
      dayName: dayName(date),
      snow: spread(byModel.map((b) => b.total)),
      byModel,
      highF: middles.length ? Math.max(...middles) : null,
      lowF: middles.length ? Math.min(...middles) : null,
    };
  });
}

export function inches(value: number): string {
  return value.toFixed(1);
}

/** True when the spread rounds to nothing: the day says "No snow". */
export function isNoSnow(snow: Spread | null): boolean {
  return snow === null || Number(inches(snow.high)) === 0;
}

/**
 * The one-sentence summary design.md asks for: the snowiest day and how far the models agree.
 * Models "disagree" when the high is more than twice the low and over 1 inch apart.
 */
export function summarize(days: SnowDay[]): string {
  const withSnow = days.filter((d) => !isNoSnow(d.snow));
  if (withSnow.length === 0) return "No model shows snow in the next few days.";
  const best = withSnow.reduce((a, b) => (b.snow!.middle > a.snow!.middle ? b : a));
  const { low, middle, high } = best.snow!;
  const amounts = `${inches(low)} to ${inches(high)} inches, with ${inches(middle)} in the middle`;
  const disagree = high - low > 1 && high > low * 2;
  return disagree
    ? `${best.dayName} brings the most snow, but models disagree on how much: ${amounts}.`
    : `${best.dayName} brings the most snow, and models roughly agree: ${amounts}.`;
}

/** "NBM", "NBM and GFS", "NBM, GEM and GFS". */
export function listWords(names: string[]): string {
  if (names.length <= 1) return names[0] ?? "";
  return `${names.slice(0, -1).join(", ")} and ${names.at(-1)}`;
}

/** The key's note on the shading, built from the models that came back, never a fixed count. */
export function shadingText(names: string[]): string {
  if (names.length === 0) return "";
  if (names.length === 1) return `Shading and dotted line: ${names[0]} only.`;
  return `Shading: lowest to highest of ${listWords(names)}. Dotted line: their middle.`;
}

/**
 * Whether the data is old enough to say when it was fetched: over an hour before `now`. Unknown
 * age (no fetch time) is not called old, because there is nothing honest to show.
 */
export function isStale(fetchedAt: string | null, now: Date): boolean {
  if (fetchedAt === null) return false;
  const fetched = Date.parse(fetchedAt);
  return Number.isFinite(fetched) && now.getTime() - fetched > 60 * 60 * 1000;
}

// --- Avalanche ---

export type DangerLevel = -1 | 0 | 1 | 2 | 3 | 4 | 5;

const DANGER_WORDS: Record<number, string> = {
  1: "Low",
  2: "Moderate",
  3: "Considerable",
  4: "High",
  5: "Extreme",
};

export interface DangerRow {
  band: "upper" | "middle" | "lower";
  bandName: string;
  /** 1 to 5, or null for "No rating" (the API's -1, or 0). */
  level: number | null;
  label: string;
}

export interface AvalancheSample {
  published_time: string;
  expires_time: string;
  bottom_line: string;
  avalanche_center: { id: string; name: string; url: string };
  zone: string;
  /** The forecaster, or null when the center does not name one. */
  author: string | null;
  /** The center's longer write-up as HTML. Some centers, such as CAIC, send null. */
  hazard_discussion: string | null;
  /** A band is null when the center does not rate it. */
  danger: {
    lower: number | null;
    middle: number | null;
    upper: number | null;
    valid_day: string;
  }[];
  forecast_avalanche_problems: {
    rank: number;
    name: string;
    likelihood: string;
    location: string[];
    size: string[];
    /** The center's own notes on this problem as HTML, or null. */
    discussion: string | null;
  }[];
}

const BAND_NAMES = {
  upper: "Above treeline",
  middle: "Near treeline",
  lower: "Below treeline",
} as const;

export function dangerLabel(level: number): string {
  const word = DANGER_WORDS[level];
  return word ? `${level} ${word}` : "No rating";
}

/** One day's danger, top band first. */
export function toDangerRows(
  sample: AvalancheSample,
  day: "current" | "tomorrow" = "current",
): DangerRow[] {
  const today = sample.danger.find((d) => d.valid_day === day);
  return (["upper", "middle", "lower"] as const).map((band) => {
    const raw = today?.[band] ?? -1;
    const level = DANGER_WORDS[raw] ? raw : null;
    return { band, bandName: BAND_NAMES[band], level, label: dangerLabel(raw) };
  });
}

/** An avalanche forecast is shown with danger colours only between publish and expiry. */
export function isCurrent(sample: AvalancheSample, now: Date): boolean {
  const published = Date.parse(sample.published_time);
  const expires = Date.parse(sample.expires_time);
  return now.getTime() >= published && now.getTime() < expires;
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
export type Band = "upper" | "middle" | "lower";

export interface AvalancheProblem {
  rank: number;
  name: string;
  likelihood: string;
  size: string;
  /** "north upper" style keys, as the API sends them. */
  locations: Set<string>;
  /** The center's own notes, or empty when it sent none. */
  notes: string[];
  /** Plain list for screen readers, such as "north, northeast above treeline". */
  locationText: string;
}

/** "veryLikely" reads "Very likely". The API's words, only spaced and capitalised. */
export function likelihoodWords(likelihood: string): string {
  const spaced = likelihood.replace(/([a-z])([A-Z])/g, "$1 $2").toLowerCase();
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

export function sizeWords(size: string[]): string {
  const values = size.map((s) => Number(s)).filter((n) => Number.isFinite(n));
  if (values.length === 0) return "Size not given";
  const low = Math.min(...values);
  const high = Math.max(...values);
  return low === high ? `Size ${low}` : `Size ${low} to ${high}`;
}

export function toProblems(sample: AvalancheSample): AvalancheProblem[] {
  return [...sample.forecast_avalanche_problems]
    .sort((a, b) => a.rank - b.rank)
    .map((p) => {
      const locations = new Set(p.location);
      const parts = (["upper", "middle", "lower"] as const)
        .map((band) => {
          const aspects = ASPECTS.filter((a) => locations.has(`${a} ${band}`));
          return aspects.length ? `${aspects.join(", ")} ${BAND_NAMES[band].toLowerCase()}` : "";
        })
        .filter(Boolean);
      return {
        rank: p.rank,
        name: p.name,
        likelihood: likelihoodWords(p.likelihood),
        size: sizeWords(p.size),
        notes: plainParagraphs(p.discussion),
        locations,
        locationText: parts.join("; "),
      };
    });
}

const ENTITIES: Record<string, string> = {
  nbsp: " ",
  amp: "&",
  lt: "<",
  gt: ">",
  quot: '"',
  apos: "'",
  lsquo: "‘",
  rsquo: "’",
  ldquo: "“",
  rdquo: "”",
  ndash: "–",
  mdash: "—",
  hellip: "…",
  deg: "°",
};

/** The center's HTML as plain text: tags dropped, so nothing from the API renders as HTML. */
export function plainText(html: string): string {
  return html
    .replace(/<[^>]*>/g, " ")
    .replace(/&(?:#(\d{1,6})|([a-z]+));/gi, (whole, code?: string, name?: string) =>
      code ? String.fromCodePoint(Number(code)) : (ENTITIES[name!.toLowerCase()] ?? whole),
    )
    .replace(/\s+/g, " ")
    .trim();
}

/** The center's HTML as plain paragraphs, one for each block or line break. */
export function plainParagraphs(html: string | null): string[] {
  return (html ?? "")
    .split(/<\/(?:p|li|div|h\d)>|<br\s*\/?>/i)
    .map(plainText)
    .filter((p) => p.length > 0);
}

/** Tomorrow's danger in one line, top band first: "4 High above treeline, 3 Considerable near and below treeline". */
export function tomorrowText(sample: AvalancheSample): string | null {
  const rows = toDangerRows(sample, "tomorrow");
  if (rows.every((row) => row.level === null)) return null;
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

// --- NWS discussion ---

export interface DiscussionSection {
  /** "Short term". */
  title: string;
  /** The period the heading gives, such as "through Friday night", or null. */
  period: string | null;
  /** "Issued at 125 PM MST Thu Feb 19 2026", as the office wrote it, or null. */
  issued: string | null;
  /** The text word for word, block by block, in the office's order. */
  blocks: DiscussionBlock[];
}

/**
 * One block of a section. "paragraph": the office's hard line wraps joined. "lines": the line
 * breaks and indents kept, for the list of watches and warnings. "table": the line breaks and
 * column spacing kept, for a block whose rows line up in columns.
 */
export interface DiscussionBlock {
  kind: "paragraph" | "lines" | "table";
  /** For "lines" and "table", the lines joined with "\n", each without its trailing spaces. */
  text: string;
}

const PROPER = /\b(mon|tues|wednes|thurs|fri|satur|sun)day\b/g;

/**
 * "THROUGH FRIDAY NIGHT" reads "through Friday night". Words with digits, words the office already
 * wrote in lower case, TAFS, AM and PM stay as sent.
 */
function lowerHeading(words: string): string {
  return words
    .split(" ")
    .map((w) => (/[\da-z]|^TAFS?$|^[AP]M\b/.test(w) ? w : w.toLowerCase()))
    .join(" ")
    .replace(PROPER, (day) => day.charAt(0).toUpperCase() + day.slice(1));
}

/** The lines above the first heading that only identify the product. The page shows them itself. */
const PRODUCT_HEADER =
  /^(\d{3}|[A-Z]{4}\d{2} [A-Z]{4} \d{6}.*|AFD[A-Z0-9]{3}|Area Forecast Discussion.*|National Weather Service .*|\d{3,4} [AP]M .*)?\s*$/;

/** Joins hard-wrapped lines. A word split at its own hyphen, "south-" then "facing", closes up. */
function joinLines(lines: string[]): string {
  return lines
    .map((line) => line.trim())
    .reduce((text, line) => (/[a-z]-$/i.test(text) ? text + line : `${text} ${line}`), "")
    .replace(/\s+/g, " ")
    .trim();
}

function toParagraphs(lines: string[]): string[] {
  const out: string[] = [];
  let open: string[] = [];
  const close = () => {
    const text = joinLines(open);
    if (text) out.push(text);
    open = [];
  };
  for (const line of lines) {
    // A blank line, a bullet, or a new state or zone entry in the list of advisories.
    const starts = /^\s*- /.test(line) || /^[A-Z]{2}\.\.\./.test(line);
    const entry = /^ {5}\S/.test(line) && /\.\s*$/.test(open.at(-1) ?? "");
    if (line.trim() === "" || starts || entry) close();
    open.push(line.replace(/^\s*- /, ""));
  }
  close();
  return out;
}

/**
 * A row of a table: a bar between cells ("BOS: 65F (1889) | 49F (2015)"), or at least two gaps of
 * two or more spaces between values ("PDT  47  32  50  35 /  10   0 100  20"). A gap right after
 * a full stop, colon or comma doesn't count: some offices put two spaces between sentences.
 */
function isRow(line: string): boolean {
  const text = line.trim();
  if (/\S \| \S/.test(text)) return true;
  return (text.match(/[^\s.!?:;,] {2,}(?=\S)/g) ?? []).length >= 2;
}

/** At least two rows, with every line a row except perhaps a title line on top. */
function isTable(lines: string[]): boolean {
  const rows = lines.filter(isRow).length;
  return rows >= 2 && lines.slice(1).every(isRow);
}

/** The lines as sent, without trailing spaces. */
function keptLines(lines: string[]): string {
  return lines.map((line) => line.trimEnd()).join("\n");
}

/**
 * Splits a section at its blank lines. A block that is a table keeps its rows and columns; in the
 * watches and warnings section, a block that lists states ("WA...High Wind Watch") keeps its line
 * breaks. Every other block becomes paragraphs.
 */
function toBlocks(lines: string[], warnings: boolean): DiscussionBlock[] {
  const out: DiscussionBlock[] = [];
  let open: string[] = [];
  const close = () => {
    if (open.length === 0) return;
    if (isTable(open)) out.push({ kind: "table", text: keptLines(open) });
    else if (warnings && open.some((line) => /^[A-Z]{2}\.\.\./.test(line))) {
      out.push({ kind: "lines", text: keptLines(open) });
    } else {
      for (const text of toParagraphs(open)) out.push({ kind: "paragraph", text });
    }
    open = [];
  };
  for (const line of lines) {
    if (line.trim() === "") close();
    else open.push(line);
  }
  close();
  return out;
}

/** Splits ".SHORT TERM /THROUGH FRIDAY NIGHT/..." or ".DISCUSSION, Issued 917 PM..." into its parts. */
function parseHeading(heading: string) {
  const [, rest = heading, issued = null] = /^(.*?),?\s+(Issued .*)$/i.exec(heading) ?? [];
  const [, name = rest, period = null] = /^(.*?)\s+\/(.*)\/$/.exec(rest) ?? [];
  const title = lowerHeading(name.replace(/^[A-Z]{3} (?=WATCHES)/i, "")).replaceAll("/", ", ");
  return {
    title: title.charAt(0).toUpperCase() + title.slice(1),
    period: period === null ? null : lowerHeading(period),
    issued,
  };
}

/** Every section of an Area Forecast Discussion, in order, with any text above the first heading. */
export function discussionSections(productText: string): DiscussionSection[] {
  const all = productText.split(/\r?\n/);
  const end = all.findIndex((line) => line.trim() === "$$");
  const body = end < 0 ? all : all.slice(0, end);
  const names = end < 0 ? [] : all.slice(end).filter((l) => !/^\s*(\$\$)?\s*$/.test(l));

  const intro: string[] = [];
  const sections: { heading: string; lines: string[] }[] = [];
  for (const line of body) {
    const heading = /^\.([A-Za-z].*?)\.\.\.(.*)$/.exec(line);
    if (heading) sections.push({ heading: heading[1]!, lines: [heading[2]!] });
    else if (line.trim() === "&&") continue;
    else if (sections.length > 0) sections.at(-1)!.lines.push(line);
    else if (!PRODUCT_HEADER.test(line) || intro.length > 0) intro.push(line);
  }

  const parsed = sections.map(({ heading, lines }) => {
    const parts = parseHeading(heading);
    const at = lines.findIndex((l) => l.trim() !== "");
    const first = at >= 0 && /^Issued at /i.test(lines[at]!.trim()) ? lines[at]!.trim() : null;
    return {
      ...parts,
      issued: parts.issued ?? first,
      blocks: toBlocks(
        first && !parts.issued ? lines.slice(at + 1) : lines,
        /warnings/i.test(parts.title),
      ),
    };
  });
  const plain = (title: string, blocks: DiscussionBlock[]) =>
    blocks.length > 0 ? [{ title, period: null, issued: null, blocks }] : [];
  return [
    ...plain("Discussion", toBlocks(intro, false)),
    ...parsed,
    ...plain(
      "Forecasters",
      names.map((n) => ({ kind: "paragraph", text: n.trim() })),
    ),
  ];
}
