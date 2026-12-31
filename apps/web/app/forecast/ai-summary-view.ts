// What the forecast screen's AI summary section shows (MEDI-186), apart from React and the network.
// The API (GET /areas/{id}/summary, MEDI-185) decides what to make and keep; this adds the screen's
// own rules: the avalanche forecast's expiry, the fixed label and one plain sentence per state.
import type { ApiSummary, ApiSummarySuggestion, SummaryResult } from "../areas/summary";
import { tooManyRequestsText } from "../../lib/rate-limit";
import { avalancheShown, type AvalancheResult } from "./avalanche-forecast";
import { dated, type Dated } from "./freshness";

/** The fixed label's first sentence, built in code, never from the model's answer. */
export const SUGGESTION_LABEL = "Suggestion, not safety guidance.";
/** The center's name when the avalanche forecast didn't say it. */
export const ANY_CENTER = "the avalanche center";

export const SUMMARY_SENTENCES = {
  loading: "Medi is making the AI summary for this area.",
  empty: "Medi has no AI summary for this area yet.",
  limitReached: "Medi has made all of today's AI summaries. Try again tomorrow.",
  unavailable: "The AI summary isn't available right now. Try again in a few minutes.",
  failed: "The AI summary didn't load. Try again in a few minutes.",
  expired:
    "There is no new avalanche forecast, so there is no AI summary until the center publishes one.",
} as const;

/** Said in place of suggestions when the page has no center ratings to show beside them. */
export const NO_RATINGS_NOTE =
  "Medi shows ride and avoid suggestions only beside the avalanche center's ratings, and there are none here right now.";

/** Why the summary shown is not today's newest: said under it. */
export const LAST_SUMMARY_NOTES = {
  limit_reached: "Medi has made all of today's AI summaries, so this is the last one.",
  unavailable: "Medi couldn't make a new AI summary, so this is the last one.",
} as const;

/** An avoid line opens with its avalanche problem; a ride line has no title. */
export type SuggestionLine = { title: string; place: string; reason: string };

export type SummaryShown =
  | {
      kind: "summary";
      text: string;
      /** When it was made, in the area's time zone; null when the API didn't say. */
      madeAt: Dated | null;
      /** Why this is an older summary, or null for a new one. */
      lastNote: string | null;
      ride: SuggestionLine[];
      avoid: SuggestionLine[];
      /** Why the API's suggestions are left out, or null when nothing is. */
      suggestionsNote: string | null;
      watch: string[];
      gaps: string[];
      label: { center: string; url: string | null };
      /** When the avalanche forecast it was made from ends; null when the page has none. */
      validUntil: string | null;
    }
  | { kind: "message"; sentence: string; alert: boolean }
  /** No Claude key on the API: the section isn't shown at all. */
  | { kind: "none" };

function line(s: ApiSummarySuggestion): SuggestionLine {
  return { title: s.title, place: s.where, reason: s.reason };
}

/** Whether the avalanche forecast the page read has expired, by its flag or its expiry time. */
export function avalancheExpired(avalanche: AvalancheResult | null, now: Date): boolean {
  if (!avalanche?.ok) return false;
  const { expired, expiresAt } = avalanche.forecast;
  if (expired) return true;
  if (!expiresAt) return false;
  const at = Date.parse(expiresAt);
  return Number.isFinite(at) && at <= now.getTime();
}

/**
 * Whether the page shows the center's rating for at least one elevation band. A link-only forecast,
 * a text summary or an unrated day has none, like a failed lookup.
 */
export function ratingsShown(avalanche: AvalancheResult | null): boolean {
  const shown = avalancheShown(avalanche);
  return (
    shown.kind === "forecast" && (shown.days[0]?.rows.some((row) => row.level !== null) ?? false)
  );
}

function shownSummary(
  summary: ApiSummary,
  avalanche: AvalancheResult | null,
  zone: string,
): SummaryShown {
  const forecast = avalanche?.ok ? avalanche.forecast : null;
  // Suggestions show only beside the center's own ratings (docs/security/ai-summary.md).
  const rated = ratingsShown(avalanche);
  const hidden = !rated && summary.ride.length + summary.avoid.length > 0;
  const url = summary.forecastUrl || forecast?.forecastUrl || null;
  return {
    kind: "summary",
    text: summary.summary,
    madeAt: summary.createdAt ? dated("aiSummary", summary.createdAt, zone) : null,
    lastNote:
      summary.status === "limit_reached" || summary.status === "unavailable"
        ? LAST_SUMMARY_NOTES[summary.status]
        : null,
    ride: rated ? summary.ride.map(line) : [],
    avoid: rated ? summary.avoid.map(line) : [],
    suggestionsNote: hidden ? NO_RATINGS_NOTE : null,
    watch: summary.watch,
    gaps: summary.gaps,
    label: { center: forecast?.center.name.trim() || ANY_CENTER, url },
    validUntil: forecast?.expiresAt ?? null,
  };
}

/**
 * The section for one answer. An expired avalanche forecast hides the summary and its suggestions,
 * whatever the API sent; with no center ratings on the page, only the suggestions are hidden.
 * A summary the API kept (at the daily limit or after a failure) shows with
 * when it was made; with no summary, each status is one plain sentence.
 */
export function summaryShown(
  result: SummaryResult,
  avalanche: AvalancheResult | null,
  now: Date,
  zone: string,
): SummaryShown {
  if (!result.ok && "failure" in result) {
    // The user's per-minute API limit (MEDI-487): say so and when to try again.
    return {
      kind: "message",
      sentence: tooManyRequestsText(result.retryAfterSeconds),
      alert: true,
    };
  }
  if (!result.ok) return { kind: "message", sentence: SUMMARY_SENTENCES.failed, alert: true };
  const { summary } = result;
  if (summary.status === "not_configured") return { kind: "none" };
  if (avalancheExpired(avalanche, now)) {
    return { kind: "message", sentence: SUMMARY_SENTENCES.expired, alert: false };
  }
  if (summary.summary) return shownSummary(summary, avalanche, zone);
  switch (summary.status) {
    case "ready":
      return { kind: "message", sentence: SUMMARY_SENTENCES.empty, alert: false };
    case "limit_reached":
      return { kind: "message", sentence: SUMMARY_SENTENCES.limitReached, alert: false };
    case "unavailable":
      return { kind: "message", sentence: SUMMARY_SENTENCES.unavailable, alert: true };
  }
}
