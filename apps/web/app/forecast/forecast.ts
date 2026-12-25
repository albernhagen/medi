// Domain for the mock forecast screen (MEDI-54): turns the trimmed Grand Mesa sample into what the
// page draws. Pure functions only: no React, no fetch, no clock. The page passes the time to judge
// expiry against, so tests and the sample stay fixed.

export type ModelKey = "nbm" | "ecmwf" | "gem" | "gfs" | "other";

export interface ModelInfo {
  /** Open-Meteo's model id, the suffix on each hourly key. */
  id: string;
  name: string;
  /** Colour group from design.md: the four named models, or the shared grey. */
  key: ModelKey;
}

/** Order matters: named models first, in the order design.md draws them (NBM, ECMWF, GEM, GFS). */
export const MODELS: readonly ModelInfo[] = [
  { id: "ncep_nbm_conus", name: "NBM", key: "nbm" },
  { id: "ecmwf_ifs", name: "ECMWF", key: "ecmwf" },
  { id: "gem_seamless", name: "GEM", key: "gem" },
  { id: "gfs_seamless", name: "GFS", key: "gfs" },
  { id: "gfs_graphcast025", name: "GraphCast", key: "other" },
  { id: "ecmwf_aifs025_single", name: "AIFS", key: "other" },
  { id: "ncep_nam_conus", name: "NAM", key: "other" },
];

export type Value = number | null;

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
  /** Local times as Open-Meteo sends them, such as "2026-02-19T00:00". */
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
  /** Each model's total for the day; null when any hour of the day is missing. */
  byModel: { model: ModelInfo; total: Value }[];
  highF: Value;
  lowF: Value;
}

export interface OpenMeteoSample {
  timezone: string;
  elevation: number;
  hourly: Record<string, (number | null)[] | string[]>;
}

const METERS_PER_FOOT = 0.3048;

export function metersToFeet(meters: number): number {
  return meters / METERS_PER_FOOT;
}

function series(hourly: OpenMeteoSample["hourly"], name: string, model: string, length: number) {
  const values = hourly[`${name}_${model}`] as Value[] | undefined;
  return Array.from({ length }, (_, i) => {
    const v = values?.[i];
    return typeof v === "number" ? v : null;
  });
}

/**
 * Open-Meteo pads a model past the end of its run with zeros (NAM after about hour 78 in the
 * sample): temperature, wind speed and wind direction all read exactly 0. Those hours are
 * missing. Returns the index of the last hour with real data, or -1 when there is none.
 */
export function lastHourWithData(temperature: Value[], wind: Value[], direction: Value[]): number {
  for (let i = temperature.length - 1; i >= 0; i--) {
    const values = [temperature[i], wind[i], direction[i]];
    if (values.some((v) => v !== null && v !== 0)) return i;
  }
  return -1;
}

export function toModelSeries(sample: OpenMeteoSample): ModelSeries[] {
  const length = sample.hourly.time?.length ?? 0;
  return MODELS.map((model) => {
    const get = (name: string) => series(sample.hourly, name, model.id, length);
    const temperature = get("temperature_2m");
    const wind = get("wind_speed_10m");
    const direction = get("wind_direction_10m");
    const precipitation = get("precipitation");
    const rain = get("rain");
    const showers = get("showers");
    const snowfall = get("snowfall");
    const gust = get("wind_gusts_10m");
    const last = lastHourWithData(temperature, wind, direction);
    const hours = temperature.map((_, i): ModelHour => {
      if (i > last) {
        return {
          temperature: null,
          snowfall: null,
          snowWater: null,
          rainWater: null,
          wind: null,
          gust: null,
          direction: null,
        };
      }
      const p = precipitation[i] ?? null;
      const r = rain[i] ?? null;
      // Showers are rain too. A model that doesn't report showers (GraphCast) adds nothing.
      const rainWater = p === null || r === null ? null : r + (showers[i] ?? 0);
      const snowWater = p === null || rainWater === null ? null : Math.max(0, p - rainWater);
      return {
        temperature: temperature[i] ?? null,
        snowfall: snowfall[i] ?? null,
        snowWater,
        rainWater,
        wind: wind[i] ?? null,
        gust: gust[i] ?? null,
        direction: direction[i] ?? null,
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

export function toHourly(sample: OpenMeteoSample): HourlyForecast {
  const models = toModelSeries(sample);
  const times = sample.hourly.time as string[];
  const at = (i: number, pick: (h: ModelHour) => Value) => models.map((m) => pick(m.hours[i]!));
  const middle = (values: Value[]) => spread(values)?.middle ?? null;
  return {
    times,
    models,
    snowTotal: times.map((_, i) => spread(models.map((m) => m.snowTotal[i]!))),
    temperature: times.map((_, i) => spread(at(i, (h) => h.temperature))),
    snowWater: times.map((_, i) => middle(at(i, (h) => h.snowWater))),
    rainWater: times.map((_, i) => middle(at(i, (h) => h.rainWater))),
    wind: times.map((_, i) => middle(at(i, (h) => h.wind))),
    gust: times.map((_, i) => middle(at(i, (h) => h.gust))),
    direction: times.map((_, i) => meanDirection(at(i, (h) => h.direction))),
  };
}

const DAY_NAMES = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

/** "2026-02-20" is a Friday. Read in UTC so the server's time zone can't shift the day. */
export function dayName(date: string): string {
  return DAY_NAMES[new Date(`${date}T00:00:00Z`).getUTCDay()]!;
}

export function toSnowDays(hourly: HourlyForecast): SnowDay[] {
  const days = new Map<string, number[]>();
  hourly.times.forEach((time, i) => {
    const date = time.slice(0, 10);
    days.set(date, [...(days.get(date) ?? []), i]);
  });
  return [...days].map(([date, indexes]) => {
    const byModel = hourly.models.map((m) => {
      const values = indexes.map((i) => m.hours[i]!.snowfall);
      // A day with a missing hour has no honest total, so the model sits this day out.
      const total = values.includes(null)
        ? null
        : values.reduce<number>((sum, v) => sum + (v as number), 0);
      return { model: { id: m.id, name: m.name, key: m.key }, total };
    });
    const middles = indexes
      .map((i) => hourly.temperature[i]?.middle)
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
  /** The text word for word, with the office's hard line wraps joined. */
  paragraphs: string[];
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
      paragraphs: toParagraphs(first && !parts.issued ? lines.slice(at + 1) : lines),
    };
  });
  const plain = (title: string, paragraphs: string[]) =>
    paragraphs.length > 0 ? [{ title, period: null, issued: null, paragraphs }] : [];
  return [
    ...plain("Discussion", toParagraphs(intro)),
    ...parsed,
    ...plain(
      "Forecasters",
      names.map((n) => n.trim()),
    ),
  ];
}
