"use server";
// Entry point: what a press in the forecast page's "Nearby stations and places" section (MEDI-306) or
// its "Recent avalanches nearby" block (MEDI-693) asks. All run on the Next.js server, which passes
// the session's token to the API; the browser never calls the API (ADR-0032). `page` is the forecast
// page's own point, bound by nearby-section.tsx and recent-avalanches-slot.tsx: a signed-out visitor
// goes to sign in and back to it. Every value comes from the browser, so each is checked before the
// API is called.
import { parseCoordinates, type Coordinates, type LookupInput } from "../../lib/coordinates";
import type { PlaceLookupResult } from "../areas/areas-map";
import { onForecast } from "./load";
import type { SnowDepthResult } from "./measured-depth";
import { ACTIVITY_DAYS, recentShown, type RecentShown } from "./recent-avalanches";

function pointFrom(latitude: unknown, longitude: unknown): Coordinates | null {
  const point = parseCoordinates({
    latitude: typeof latitude === "number" ? String(latitude) : "",
    longitude: typeof longitude === "number" ? String(longitude) : "",
  });
  return point.ok ? point.coordinates : null;
}

/**
 * A SNOTEL station's last 30 days of depth, from the API's GET /snow/depth asked at the station's
 * own place. One press on a station's row makes one call.
 */
export async function stationDepthAction(
  page: LookupInput,
  latitude: unknown,
  longitude: unknown,
): Promise<SnowDepthResult> {
  const point = pointFrom(latitude, longitude);
  if (!point) return { ok: false, failure: "unavailable" };
  return onForecast(page, (api) => api.getSnowDepth(point));
}

/** The small map's card: a pressed point's name and elevation, one call for one press. */
export async function lookUpNearbyAction(
  page: LookupInput,
  latitude: unknown,
  longitude: unknown,
): Promise<PlaceLookupResult> {
  const point = pointFrom(latitude, longitude);
  if (!point) return { ok: false, failure: "unavailable" };
  return onForecast(page, (api) => api.lookupPlace(point));
}

/**
 * The avalanches reported near the page's own point over the days pressed, 7 or 30 (MEDI-693): one
 * call for one press. It sends back only what the block shows, never a reporter's words.
 */
export async function recentAvalanchesAction(
  page: LookupInput,
  zone: string,
  days: unknown,
): Promise<RecentShown> {
  const point = parseCoordinates(page);
  const asked = ACTIVITY_DAYS.find((d) => d === days);
  if (!point.ok || !asked) return { kind: "failed" };
  const result = await onForecast(page, (api) =>
    api.getAvalancheActivity(point.coordinates, asked),
  );
  return recentShown(result, asked, zone);
}
