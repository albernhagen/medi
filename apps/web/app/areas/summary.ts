// An area's AI summary and suggestions: the API's GET /areas/{id}/summary (MEDI-185). A separate
// call from the glance, so a slow Claude call never holds up the rest of the screen (ADR-0072).

import type { RateLimited } from "../../lib/rate-limit";

/** ready, or why there is no new summary: the daily cap, a failure, or no Claude key. */
export const SUMMARY_STATUSES = [
  "ready",
  "limit_reached",
  "unavailable",
  "not_configured",
] as const;
export type SummaryStatus = (typeof SUMMARY_STATUSES)[number];

/** Elevation bands, relative to treeline. */
export const SUMMARY_BANDS = ["below", "near", "above"] as const;
export type SummaryBand = (typeof SUMMARY_BANDS)[number];
export const SUMMARY_ASPECTS = ["N", "NE", "E", "SE", "S", "SW", "W", "NW"] as const;
export type SummaryAspect = (typeof SUMMARY_ASPECTS)[number];

/** Aspects that all apply in each of the bands. */
export type ApiSummaryPlace = { aspects: SummaryAspect[]; bands: SummaryBand[] };

/** One line to ride or avoid. The API groups the places, so one avalanche problem is one line. */
export type ApiSummarySuggestion = {
  /** The avalanche problem or danger rating; empty for a ride line. */
  title: string;
  /** The places in words, such as "N to E, above treeline"; empty when the API can't read them. */
  where: string;
  places: ApiSummaryPlace[];
  reason: string;
};

export type ApiSummary = {
  status: SummaryStatus;
  /** The summary text; empty when the API has none to show. */
  summary: string;
  ride: ApiSummarySuggestion[];
  avoid: ApiSummarySuggestion[];
  watch: string[];
  gaps: string[];
  /** When the summary was made, ISO 8601 in UTC; null with no summary. */
  createdAt: string | null;
  /** The center's forecast page; empty when the area has none. */
  forecastUrl: string;
};

/** The summary, or nothing when the API couldn't be read for this area. */
export type SummaryResult = { ok: true; summary: ApiSummary } | { ok: false } | RateLimited;

/** Port: the API's GET /areas/{id}/summary, for the session's user. lib/medi-api-client.ts is the adapter. */
export interface SummarySource {
  getAreaSummary(id: string): Promise<SummaryResult>;
}
