// Domain for the public reports on a Canadian forecast page (MEDI-77): the API's GET
// /avalanche/reports answer (docs/features/avalanche-canada-reports.md), when to ask for it and
// what the page shows from it, in the Field reports list (recent-avalanches.ts, MEDI-764). Pure functions
// only: no React, no fetch, no clock.

import { milesToKm, UNIT_SYSTEM, type UnitSystem } from "../../lib/units";
import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import type { ForecastState } from "./forecast";
import { isCanadian } from "./town-forecast";
import type { RateLimited } from "../../lib/rate-limit";

/** Avalanche Canada's Mountain Information Network, where the public posts the reports. */
export const MIN_URL = "https://avalanche.ca/min";
/** The credit's words, as the activity answer names this source. */
export const MIN_NAME = "Avalanche Canada Mountain Information Network";

export interface ApiReportedAvalanche {
  /** Avalanche Canada's codes, or empty: "1", "W, NW", "belowTreeline", "natural", "stormSlab". */
  size: string;
  aspect: string;
  elevation: string;
  trigger: string;
  problem: string;
}

export interface ApiPublicReport {
  id: string;
  /** YYYY-MM-DD, the day of the observation. */
  date: string;
  distanceMiles: number;
  /** A stranger's plain text: render as text, never HTML. */
  title: string;
  region: string;
  /** Codes such as "skiing" or "iceClimbing". */
  activities: string[];
  sawAvalanche: boolean;
  /** Codes such as "whumpfing" or "none". */
  instability: string[];
  /** A stranger's plain text, line breaks kept. */
  comments: string;
  avalanches: ApiReportedAvalanche[];
}

export interface ApiPublicReports {
  /** Newest first, at most 20. */
  reports: ApiPublicReport[];
  /** How many were found within 50 km and 7 days, listed or not. */
  total: number;
}

export type PublicReportsResult =
  { ok: true; reports: ApiPublicReports } | { ok: false } | RateLimited;

/** Port: where a point's public reports come from. lib/medi-api-client.ts is the adapter. */
export interface PublicReportsSource {
  getPublicReports(coordinates: Coordinates): Promise<PublicReportsResult>;
}

/** Whether the page shows the public reports: only for a point the forecast says is Canadian. */
export function asksReports(state: ForecastState): boolean {
  return isCanadian(state);
}

/** The public reports for the typed point, or null when the page doesn't ask. */
export async function lookUpReports(
  state: ForecastState,
  source: PublicReportsSource,
): Promise<PublicReportsResult | null> {
  if (!asksReports(state)) return null;
  const parsed = parseCoordinates(state.input);
  if (!parsed.ok) return null;
  return source.getPublicReports(parsed.coordinates);
}

/** Avalanche Canada's codes in plain words: "shootingCracks" is "Shooting cracks". */
export function codeWords(code: string): string {
  const words = code
    .trim()
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/[_-]+/g, " ")
    .toLowerCase();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** "Saturday, Dec 24" for a YYYY-MM-DD day, or the text as sent when it isn't one. */
export function reportDay(date: string): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date);
  if (!match) return date;
  const day = new Date(Date.UTC(Number(match[1]), Number(match[2]) - 1, Number(match[3])));
  if (Number.isNaN(day.getTime())) return date;
  return day.toLocaleDateString("en-US", {
    weekday: "long",
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });
}

/** "Under a mile away" or "12.4 miles away"; in metric "Under 1 km away" or "20.0 km away". */
export function distanceWords(miles: number, units: UnitSystem = UNIT_SYSTEM): string {
  if (units === "metric") {
    const km = milesToKm(miles);
    return km < 1 ? "Under 1 km away" : `${km.toFixed(1)} km away`;
  }
  if (miles < 1) return "Under a mile away";
  return `${miles.toFixed(1)} miles away`;
}

/** "Signs of instability: Whumpfing, Shooting cracks", "No signs of instability", or null. */
export function instabilityWords(codes: string[]): string | null {
  const signs = codes.filter((c) => c !== "none").map(codeWords);
  if (signs.length > 0) return `Signs of instability: ${signs.join(", ")}`;
  if (codes.includes("none")) return "No signs of instability";
  return null;
}

/**
 * "Size 1, storm slab, W aspect, below treeline, natural trigger", or null with nothing known.
 * What the poster marked "unsure" is left out.
 */
export function avalancheWords(a: ApiReportedAvalanche): string | null {
  const known = (code: string) => (code === "unsure" ? "" : code);
  const words = (code: string) => codeWords(known(code)).toLowerCase();
  const aspect = known(a.aspect);
  const parts = [
    known(a.size) ? `Size ${a.size}` : "",
    words(a.problem),
    aspect ? `${aspect.replaceAll(", ", " and ")} aspect${aspect.includes(",") ? "s" : ""}` : "",
    words(a.elevation),
    words(a.trigger) ? `${words(a.trigger)} trigger` : "",
  ].filter(Boolean);
  if (parts.length === 0) return null;
  const text = parts.join(", ");
  return text.charAt(0).toUpperCase() + text.slice(1);
}

export interface ReportShown {
  id: string;
  day: string;
  distance: string;
  title: string;
  /** "Selkirks. Skiing, ice climbing.", or empty. */
  context: string;
  sawAvalanche: boolean;
  avalanches: string[];
  instability: string | null;
  comments: string;
}

export type ReportsShown =
  | { kind: "failed" }
  | { kind: "rate_limited"; retryAfterSeconds: number | null }
  | { kind: "none" }
  | { kind: "list"; reports: ReportShown[]; total: number };

function shownReport(r: ApiPublicReport, units: UnitSystem): ReportShown {
  const activities = r.activities.map((a, i) => (i ? codeWords(a).toLowerCase() : codeWords(a)));
  // "Selkirks. Skiing, ice climbing."
  const context = [r.region, activities.join(", ")]
    .filter(Boolean)
    .map((part) => `${part}.`)
    .join(" ");
  return {
    id: r.id,
    day: reportDay(r.date),
    distance: distanceWords(r.distanceMiles, units),
    title: r.title || "Untitled report",
    context,
    sawAvalanche: r.sawAvalanche,
    avalanches: r.sawAvalanche
      ? r.avalanches.map(avalancheWords).filter((t): t is string => t !== null)
      : [],
    instability: instabilityWords(r.instability),
    comments: r.comments,
  };
}

/** What the public reports answer says: a failure, that there are none, or the reports. */
export function reportsShown(
  result: PublicReportsResult | null,
  units: UnitSystem = UNIT_SYSTEM,
): ReportsShown {
  if (result && !result.ok && "failure" in result) {
    return { kind: "rate_limited", retryAfterSeconds: result.retryAfterSeconds };
  }
  if (!result || !result.ok) return { kind: "failed" };
  const { reports, total } = result.reports;
  // Reports were found but none could be read: that isn't "no one has posted".
  if (reports.length === 0) return { kind: total > 0 ? "failed" : "none" };
  return {
    kind: "list",
    reports: reports.map((report) => shownReport(report, units)),
    total: Math.max(total, reports.length),
  };
}
