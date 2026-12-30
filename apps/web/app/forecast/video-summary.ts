// What Chris Tomer's newest "Mountain Weather Update" video says for a saved area: the API's
// GET /areas/{id}/video-summary (MEDI-408, ADR-0189). A call of its own, because Claude can take
// several seconds the first time a county is asked about.
import type { Coordinates } from "../../lib/coordinates";
import type { RateLimited } from "../../lib/rate-limit";
import { savedAt, type AreasResult } from "../areas/areas";

export type ApiVideoSummary = {
  /** Plain text of at most 120 words. */
  summary: string;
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

/** "Wed, Dec 30", in the point's zone. */
export function videoDate(iso: string, zone: string): string {
  return new Intl.DateTimeFormat("en-US", {
    weekday: "short",
    month: "short",
    day: "numeric",
    timeZone: zone,
  }).format(new Date(iso));
}
