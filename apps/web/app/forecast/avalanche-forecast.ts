// Domain for the avalanche part of the forecast page (MEDI-102): the API's GET /avalanche/forecast
// answer (docs/features/avalanche-forecast.md), when to ask for it and what the page shows from it.
// Pure functions only: no React, no fetch, no clock. The API decides expiry against its own clock.

import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import type { ForecastState } from "./forecast";
import { isCanadian } from "./town-forecast";

/** Where to look when Medi couldn't get the avalanche forecast. */
export const AVALANCHE_ORG_URL = "https://avalanche.org/";

/**
 * Centers with a field reports or observations page Medi knows of, by the API's center id. Other
 * centers get a link to their own site. Medi lists no US reports itself: avalanche.org's API needs
 * an approved origin and CAIC has no public feed (MEDI-102).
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

export interface ApiDangerBand {
  /** 1 (Low) to 5 (Extreme), or null when the center gave no rating. */
  level: number | null;
}

export interface ApiDangerDay {
  /** "today" or "tomorrow": the days of the forecast, not of the clock. */
  day: string;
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
  size: { min: number; max: number } | null;
  /** "north upper" style keys: an aspect and an elevation band. */
  locations: string[];
  /** HTML with basic tags only. */
  discussion: string;
}

export interface ApiAvalancheForecast {
  zone: { name: string; url: string | null };
  center: { id: string; name: string; url: string | null };
  /** Empty when the center names no one. */
  author: string;
  /** ISO. */
  issuedAt: string;
  /** ISO, or null when the center gave no expiry time. */
  expiresAt: string | null;
  expired: boolean;
  kind: "forecast" | "summary";
  linkOnly: boolean;
  overallDanger: ApiDangerBand | null;
  danger: ApiDangerDay[];
  problems: ApiAvalancheProblem[];
  bottomLine: string;
  discussion: string;
  /** The original on the center's site, http or https only. */
  forecastUrl: string;
}

// "no_zone", "off_season" and "no_forecast" are the API's 404 codes. "unavailable": anything else.
export type AvalancheFailure = "no_zone" | "off_season" | "no_forecast" | "unavailable";

export type AvalancheResult =
  { ok: true; forecast: ApiAvalancheForecast } | { ok: false; failure: AvalancheFailure };

/** Port: where a point's avalanche forecast comes from. lib/medi-api-client.ts is the adapter. */
export interface AvalancheForecastSource {
  getAvalancheForecast(coordinates: Coordinates): Promise<AvalancheResult>;
}

/**
 * Whether the page asks for the avalanche forecast. Never for a Canadian point (avalanche.org is US
 * only; Canada is MEDI-76) or one outside the US and Canada. A failed weather forecast doesn't stop
 * it, so the avalanche forecast still shows when the weather is at its daily limit.
 */
export function asksAvalanche(state: ForecastState): boolean {
  if (state.status === "form") return false;
  if (state.status === "failed") return state.failure !== "not_covered";
  return !isCanadian(state);
}

/** The avalanche forecast for the typed point, or null when the page doesn't ask. */
export async function lookUpAvalanche(
  state: ForecastState,
  source: AvalancheForecastSource,
): Promise<AvalancheResult | null> {
  if (!asksAvalanche(state)) return null;
  const parsed = parseCoordinates(state.input);
  if (!parsed.ok) return null;
  return source.getAvalancheForecast(parsed.coordinates);
}

const DANGER_WORDS = ["Low", "Moderate", "Considerable", "High", "Extreme"];

export const BAND_NAMES: Record<Band, string> = {
  upper: "Above treeline",
  middle: "Near treeline",
  lower: "Below treeline",
};

export interface DangerRow {
  band: Band;
  bandName: string;
  /** 1 to 5, or null for "No rating". */
  level: number | null;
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

/** One day's danger, top band first. */
export function dangerRows(day: ApiDangerDay): DangerRow[] {
  return (["upper", "middle", "lower"] as const).map((band) => {
    const level = rated(day[band].level);
    return { band, bandName: BAND_NAMES[band], level, label: dangerLabel(level) };
  });
}

/** Whether no band of the day has a rating. */
export function noRating(rows: DangerRow[]): boolean {
  return rows.every((row) => row.level === null);
}

/** A day's danger in one line, top band first: "4 High above treeline, 3 Considerable near and below treeline". */
export function dangerText(rows: DangerRow[]): string {
  if (noRating(rows)) return "No rating";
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

export interface AvalancheProblem {
  rank: number;
  name: string;
  /** "Very likely", or null when the center gave none. */
  likelihood: string | null;
  /** "Size 1 to 1.5", or null when the center gave none. */
  size: string | null;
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
  const low = Math.min(size.min, size.max);
  const high = Math.max(size.min, size.max);
  return low === high ? `Size ${low}` : `Size ${low} to ${high}`;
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
      return {
        rank: p.rank,
        name: p.name,
        likelihood: p.likelihood ? likelihoodWords(p.likelihood) : null,
        size: p.size ? sizeWords(p.size) : null,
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

export type AvalancheShown =
  | {
      kind: "forecast";
      forecast: ApiAvalancheForecast;
      /** The forecast's first day. Null when it sent no day. */
      today: DangerRow[] | null;
      tomorrow: DangerRow[] | null;
    }
  | { kind: "link_only"; forecast: ApiAvalancheForecast; overall: DangerRow }
  | { kind: "summary"; forecast: ApiAvalancheForecast }
  | { kind: "expired"; forecast: ApiAvalancheForecast }
  | { kind: "no_zone" }
  | { kind: "off_season" }
  | { kind: "no_forecast" }
  | { kind: "failed" };

/**
 * What the avalanche section shows. An expired forecast is only that it expired, with no rating
 * and none of its old text, whatever else the answer has.
 */
export function avalancheShown(result: AvalancheResult | null): AvalancheShown {
  if (!result) return { kind: "failed" };
  if (!result.ok) {
    return result.failure === "unavailable" ? { kind: "failed" } : { kind: result.failure };
  }
  const { forecast } = result;
  if (forecast.expired) return { kind: "expired", forecast };
  if (forecast.linkOnly) {
    const level = rated(forecast.overallDanger?.level ?? null);
    return {
      kind: "link_only",
      forecast,
      overall: { band: "upper", bandName: "Whole zone", level, label: dangerLabel(level) },
    };
  }
  if (forecast.kind === "summary") return { kind: "summary", forecast };
  const day = (name: string) => {
    const found = forecast.danger.find((d) => d.day === name);
    return found ? dangerRows(found) : null;
  };
  return { kind: "forecast", forecast, today: day("today"), tomorrow: day("tomorrow") };
}
