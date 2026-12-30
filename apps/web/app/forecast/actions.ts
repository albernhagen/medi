"use server";
// Entry point: what a press in the forecast page's "Nearby stations and places" section asks
// (MEDI-306). Both run on the Next.js server, which passes the session's token to the API; the
// browser never calls the API (ADR-0032). `page` is the forecast page's own point, bound by
// nearby-section.tsx: a signed-out visitor goes to sign in and back to it. Every value comes from
// the browser, so each point is checked before the API is called.
import { parseCoordinates, type Coordinates, type LookupInput } from "../../lib/coordinates";
import type { PlaceLookupResult } from "../areas/areas-map";
import { onForecast } from "./load";
import type { SnowDepthResult } from "./measured-depth";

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
