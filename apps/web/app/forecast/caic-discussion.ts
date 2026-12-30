// Domain for CAIC's Regional Discussion on a Colorado forecast page (MEDI-84): the API's GET
// /avalanche/discussion answer (docs/features/caic-regional-discussion.md), when to ask for it and
// what the page shows. The API decides who sees the text; the page only shows what it gets. Pure
// functions only: no React, no fetch, no clock.

import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import type { AvalancheResult } from "./avalanche-forecast";
import type { ForecastState } from "./forecast";
import type { RateLimited } from "../../lib/rate-limit";

/** CAIC's site: the link every account sees. */
export const CAIC_URL = "https://avalanche.state.co.us/";
/** avalanche.org's id for the Colorado Avalanche Information Center. */
export const CAIC_CENTER_ID = "CAIC";

export type CaicStatus = "shown" | "link_only" | "paused" | "none" | "failed";

export interface ApiRegionalDiscussion {
  title: string;
  issuedAt: string;
  /** Null when CAIC gave no expiry time. */
  expiresAt: string | null;
  expired: boolean;
  /** HTML with only basic tags; parsed again by center-html before it shows. */
  content: string;
}

export interface ApiCaicDiscussion {
  status: CaicStatus;
  /** Null unless status is "shown". */
  discussion: ApiRegionalDiscussion | null;
}

export type CaicDiscussionResult =
  { ok: true; answer: ApiCaicDiscussion } | { ok: false } | RateLimited;

/** Port: where the Regional Discussion comes from. lib/medi-api-client.ts is the adapter. */
export interface CaicDiscussionSource {
  getCaicDiscussion(coordinates: Coordinates): Promise<CaicDiscussionResult>;
}

/** Whether the page has a Regional Discussion section: only for a current CAIC forecast. */
export function asksCaicDiscussion(avalanche: AvalancheResult | null): boolean {
  return (
    avalanche !== null &&
    avalanche.ok &&
    avalanche.forecast.center.id === CAIC_CENTER_ID &&
    avalanche.forecast.source.name === "avalanche.org"
  );
}

/** The Regional Discussion for the typed point, or null when the page has no section for it. */
export async function lookUpCaicDiscussion(
  state: ForecastState,
  avalanche: Promise<AvalancheResult | null>,
  source: CaicDiscussionSource,
): Promise<CaicDiscussionResult | null> {
  if (!asksCaicDiscussion(await avalanche)) return null;
  const parsed = parseCoordinates(state.input);
  if (!parsed.ok) return null;
  return source.getCaicDiscussion(parsed.coordinates);
}

export type CaicShown =
  | { kind: "text"; discussion: ApiRegionalDiscussion }
  | { kind: "expired"; discussion: ApiRegionalDiscussion }
  /** Another account, or no text right now: the link alone. */
  | { kind: "link" }
  /** CAIC asked not to be fetched, so Medi stopped for a day. */
  | { kind: "paused" }
  /** The user's per-minute API limit (MEDI-487). */
  | { kind: "rate_limited"; retryAfterSeconds: number | null }
  | { kind: "failed" };

/**
 * What the section shows. An expired discussion is only that it expired, with none of its old
 * text, as the avalanche forecast does.
 */
export function caicShown(result: CaicDiscussionResult | null): CaicShown {
  if (result && !result.ok && "failure" in result) {
    return { kind: "rate_limited", retryAfterSeconds: result.retryAfterSeconds };
  }
  if (!result || !result.ok) return { kind: "failed" };
  const { status, discussion } = result.answer;
  switch (status) {
    case "shown":
      if (!discussion) return { kind: "failed" };
      return discussion.expired || discussion.expiresAt === null
        ? { kind: "expired", discussion }
        : { kind: "text", discussion };
    case "paused":
      return { kind: "paused" };
    case "failed":
      return { kind: "failed" };
    case "link_only":
    case "none":
      return { kind: "link" };
  }
}
