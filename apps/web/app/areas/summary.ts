// An area's AI summary and suggestions: the API's GET /areas/{id}/summary (MEDI-185). A separate
// call from the glance, so a slow Claude call never holds up the rest of the screen (ADR-0072).

/** ready, or why there is no new summary: the daily cap, a failure, or no Claude key. */
export const SUMMARY_STATUSES = [
  "ready",
  "limit_reached",
  "unavailable",
  "not_configured",
] as const;
export type SummaryStatus = (typeof SUMMARY_STATUSES)[number];

/** Elevation bands, relative to treeline. */
export type SummaryBand = "below" | "near" | "above";

export type ApiSummarySuggestion = {
  aspect: string;
  band: SummaryBand;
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
export type SummaryResult = { ok: true; summary: ApiSummary } | { ok: false };

/** Port: the API's GET /areas/{id}/summary, for the session's user. lib/medi-api-client.ts is the adapter. */
export interface SummarySource {
  getAreaSummary(id: string): Promise<SummaryResult>;
}
