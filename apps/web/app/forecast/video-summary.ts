// The newest summary Medi has of what Chris Tomer says for a saved area in a "Mountain Weather Update"
// video: the API's GET /areas/{id}/video-summary (MEDI-408, ADR-0189, ADR-0952). A call of its own,
// because Claude can take several seconds when nothing is stored for an area.
import type { RateLimited } from "../../lib/rate-limit";
import { knownZone } from "./time-text";

export type ApiVideo = {
  title: string;
  /** The video on YouTube, https. */
  url: string;
  /** ISO 8601, in UTC. */
  publishedAt: string;
};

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
  /** The video the text is from, which may be days old. */
  video: ApiVideo;
};

/**
 * `video` is null when Medi has no summary for the area, which never means he said nothing about it.
 * `newest` is the newest video Medi knows, when the summary isn't from it or there is none.
 */
export type VideoSummaryAnswer = {
  ok: true;
  video: ApiVideoSummary | null;
  newest: ApiVideo | null;
};
export type VideoSummaryResult = VideoSummaryAnswer | { ok: false } | RateLimited;

/** Port: the API's GET /areas/{id}/video-summary. lib/medi-api-client.ts is the adapter. */
export interface VideoSummarySource {
  getAreaVideoSummary(id: string): Promise<VideoSummaryResult>;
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
    timeZone: knownZone(zone),
  }).format(new Date(iso));
}

/** The calendar day in the zone, counted in days since 1970. */
function dayNumber(at: Date, zone: string): number {
  const day = new Intl.DateTimeFormat("en-CA", { timeZone: knownZone(zone) }).format(at);
  return Date.parse(day) / 86_400_000;
}

/**
 * Says the video's day in words when it is older than yesterday's in the point's zone, else null. The email
 * has the same words (oldVideo in apps/api/internal/digest/freshness.go).
 */
export function oldVideoText(publishedAt: string, zone: string, now: Date): string | null {
  if (dayNumber(now, zone) - dayNumber(new Date(publishedAt), zone) < 2) return null;
  return `From his video of ${videoDate(publishedAt, zone)}. Medi has no newer summary for this area yet.`;
}
