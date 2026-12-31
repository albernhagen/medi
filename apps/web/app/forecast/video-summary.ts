// What Chris Tomer's newest "Mountain Weather Update" video says for a saved area: the API's
// GET /areas/{id}/video-summary (MEDI-408, ADR-0189). A call of its own, because Claude can take
// several seconds the first time a county is asked about.
import type { Coordinates } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import { savedAt, type AreasResult } from "../areas/areas";

export type ApiVideoSummary = {
  /**
   * The takeaway: one or two plain sentences. Empty when it failed the API's check and only lines are
   * left (MEDI-772), or when he speaks only of the rest of the state (MEDI-775). An API from before MEDI-667 sends one paragraph here.
   */
  summary: string;
  /** The lines after it, each empty when he says nothing for it or the API doesn't send it. */
  storms: { when: string; what: string }[];
  amounts: string;
  dependsOn: string;
  changed: string;
  windAndTemperature: string;
  /** What he says for the other parts of the state or province, and its name (MEDI-775). Both or neither. */
  restOfState: string;
  state: string;
  video: {
    title: string;
    /** The video on YouTube, https. */
    url: string;
    /** ISO 8601, in UTC. */
    publishedAt: string;
  };
};

/** The summary, null when the API has nothing to show, or a failure. */
export type VideoSummaryResult =
  { ok: true; video: ApiVideoSummary | null } | { ok: false } | RateLimited;

/** Port: the API's GET /areas/{id}/video-summary. lib/medi-api-client.ts is the adapter. */
export interface VideoSummarySource {
  getAreaVideoSummary(id: string): Promise<VideoSummaryResult>;
}

/**
 * The summary for the saved area at the point, or null for any other point, when there is none and
 * on a failure: the page is whole without it. Only a saved area makes a request.
 */
export async function videoSummaryFor(
  areas: Promise<AreasResult>,
  point: Coordinates,
  load: (areaId: string) => Promise<VideoSummaryResult>,
): Promise<ApiVideoSummary | null> {
  const saved = await areas;
  const area = saved.ok ? savedAt(saved.areas, point) : undefined;
  if (!area) return null;
  const result = await load(area.id);
  return result.ok ? result.video : null;
}

/**
 * The labelled lines with content, in the page's order; "Storms" has an item per storm. The email has
 * the same labels and order (apps/api/internal/digest/template.go).
 */
export function videoLines(video: ApiVideoSummary): { label: string; items: string[] }[] {
  const line = (label: string, text: string) => ({ label, items: text ? [text] : [] });
  return [
    { label: "Storms", items: video.storms.map(({ when, what }) => `${when}: ${what}`) },
    line("How much", video.amounts),
    line(`Rest of ${video.state}`, video.state ? video.restOfState : ""),
    line("How sure he is", video.dependsOn),
    line("What changed", video.changed),
    line("Wind and temperature", video.windAndTemperature),
  ].filter(({ items }) => items.length > 0);
}

/** "Wed, Dec 30", in the point's zone. */
export function videoDate(iso: string, zone: string): string {
  return new Intl.DateTimeFormat("en-US", {
    weekday: "short",
    month: "short",
    day: "numeric",
    timeZone: zone,
  }).format(new Date(iso));
}
