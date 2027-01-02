"use server";
// Entry point: what a press in the forecast page's "Nearby stations and places" section (MEDI-306) or
// on its Maps view's map (MEDI-811),
// its "Recent reports nearby" block (MEDI-693), its History section (MEDI-701) or "Try again" in its charts
// (MEDI-654) asks. All run
// on the Next.js server, which passes the session's token to the API; the browser never calls the API
// (ADR-0032). `page` is the forecast page's own point, bound by nearby-section.tsx,
// maps-section.tsx, recent-avalanches-slot.tsx, history-section.tsx and page.tsx: a signed-out visitor goes to sign in and back to it, except
// from "Try again", which says the sign-in ended. Every value comes from the browser, so each is
// checked before the API is called.
import { parseCoordinates, type Coordinates, type LookupInput } from "../../lib/coordinates";
import { unitsFrom } from "../../lib/units";
import type { PlaceLookupResult } from "../areas/areas-map";
import { elevationInput } from "../areas/elevations";
import { dateIn } from "./avalanche-forecast";
import { HISTORY_RANGES, historyRange, historyShown, type HistoryShown } from "./history";
import { loadHistory, onForecast, reloadProbabilities } from "./load";
import type { SnowDepthResult } from "./measured-depth";
import type { NearbyPlacesResult } from "./nearby";
import type { ProbabilityResult } from "./probabilities";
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

/**
 * The named places near the page's own point, for the Maps view's Places switch (MEDI-811): one call, the
 * first time it is turned on.
 */
export async function mapPlacesAction(page: LookupInput): Promise<NearbyPlacesResult> {
  const point = parseCoordinates(page);
  if (!point.ok) return { ok: false };
  return onForecast(page, (api) => api.getNearbyPlaces(point.coordinates));
}

/** The map's card: a pressed point's name and elevation, one call for one press. */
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
 * The avalanches and field reports near the page's own point over the days pressed, 7 or 30 (MEDI-693):
 * one call for one press. It sends back only what the block shows, in the page's own `units`: a press
 * doesn't ask GET /me again.
 */
export async function recentAvalanchesAction(
  page: LookupInput,
  zone: string,
  units: unknown,
  days: unknown,
): Promise<RecentShown> {
  const point = parseCoordinates(page);
  const asked = ACTIVITY_DAYS.find((d) => d === days);
  if (!point.ok || !asked) return { kind: "failed" };
  const result = await onForecast(page, (api) =>
    api.getAvalancheActivity(point.coordinates, asked),
  );
  return recentShown(result, asked, zone, unitsFrom(units));
}

/**
 * The days Medi saved about the page's own point, over the range pressed in History (MEDI-701): one call for
 * one press. `zone` is the point's time zone, for which day is today; an unknown one is a failure.
 */
export async function historyAction(
  page: LookupInput,
  zone: unknown,
  range: unknown,
): Promise<HistoryShown> {
  const asked = HISTORY_RANGES.find((one) => one === range);
  if (!asked || typeof zone !== "string") return { kind: "failed", range: historyRange(range) };
  return historyShown(asked, await loadHistory(page, asked, dateIn(new Date(), zone)));
}

/**
 * The likely range and the chances for the page's own point and elevation, asked for again after they
 * failed (MEDI-654): one call for one press. Null when the point or the elevation isn't one.
 */
export async function retryProbabilitiesAction(
  page: LookupInput,
  elevationFeet: unknown,
): Promise<ProbabilityResult | null> {
  const point = parseCoordinates(page);
  const feet = typeof elevationFeet === "number" ? elevationInput(String(elevationFeet)) : null;
  if (!point.ok || (elevationFeet !== null && feet === null)) return null;
  return reloadProbabilities({ latitude: page.latitude, longitude: page.longitude }, feet);
}
