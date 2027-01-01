// Adapter for the browser: the area page's Maps view asks Medi's own routes, never the API (ADR-0032), as
// the Avalanches layer does (avalanche-map-client.ts). The map library fetches the snow pictures itself.
import type { MapStationsResult, SnowPointResult } from "../app/forecast/maps";
import type { Coordinates } from "./coordinates";

type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

export const POINT_ROUTE = "/forecast/maps/point";
export const STATIONS_ROUTE = "/forecast/maps/stations";

/** How long the view waits for Medi's route; the route waits 5 seconds less for the API. */
export const MAPS_TIMEOUT_MS = 20_000;

/**
 * Asks one of Medi's routes about a point. The route has already checked the API's answer field by field, so
 * only the envelope is checked here. A failed call, an odd body or a timeout is `ok: false`; a session that
 * has ended is "signed_out".
 */
async function ask<T>(
  fetch: Fetch,
  route: string,
  { latitude, longitude }: Coordinates,
  signal: AbortSignal,
  holds: "point" | "stations",
): Promise<T | { ok: false } | "signed_out"> {
  const query = new URLSearchParams({
    latitude: String(latitude),
    longitude: String(longitude),
  });
  let body: unknown;
  try {
    const response = await fetch(`${route}?${query}`, {
      headers: { accept: "application/json" },
      credentials: "same-origin",
      signal: AbortSignal.any([signal, AbortSignal.timeout(MAPS_TIMEOUT_MS)]),
    });
    // With no session cookie left, proxy.ts answers with a redirect to sign-in instead of a 401.
    if (response.status === 401 || response.redirected) return "signed_out";
    if (!response.ok) return { ok: false };
    body = await response.json();
  } catch {
    return { ok: false };
  }
  const answer = body as Partial<Record<"ok" | "failure" | "point" | "stations", unknown>> | null;
  if (answer?.ok === true && answer[holds]) return body as T;
  return answer?.failure === "rate_limited" ? (body as T) : { ok: false };
}

/** NOAA's snow at a point. */
export const snowPointFromBrowser = (fetch: Fetch, point: Coordinates, signal: AbortSignal) =>
  ask<SnowPointResult>(fetch, POINT_ROUTE, point, signal, "point");

/** Every snow station round a point. */
export const stationsFromBrowser = (fetch: Fetch, point: Coordinates, signal: AbortSignal) =>
  ask<MapStationsResult>(fetch, STATIONS_ROUTE, point, signal, "stations");
