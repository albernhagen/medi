// Adapter for the browser: the Maps view asks Medi's own routes for NOAA's snow at a point and the snow
// stations, never the API (ADR-0032), as the Avalanches layer does (avalanche-map-client.ts). The map
// library asks for the snow's pictures itself.
import type { MapStationsResult, SnowPointResult } from "../app/forecast/maps";
import type { Coordinates } from "./coordinates";

type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

/** How long the view waits for a route; the route waits 15 seconds for the API. */
export const MAPS_TIMEOUT_MS = 20_000;

/**
 * Asks one route about a point. The route has checked the API's answer field by field, so only the
 * envelope is checked here. A failed call, an odd body or a timeout is `ok: false`; a session that has
 * ended is "signed_out".
 */
async function ask<Result extends { ok: boolean }>(
  fetch: Fetch,
  route: string,
  { latitude, longitude }: Coordinates,
  has: "snow" | "stations",
  signal: AbortSignal,
): Promise<Result | { ok: false } | "signed_out"> {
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
  const answer = body as Record<string, unknown> | null;
  if (answer?.ok === true && answer[has]) return body as Result;
  return answer?.failure === "rate_limited" ? (body as Result) : { ok: false };
}

export const snowFromBrowser = (fetch: Fetch, point: Coordinates, signal: AbortSignal) =>
  ask<SnowPointResult>(fetch, "/forecast/maps/point", point, "snow", signal);

export const stationsFromBrowser = (fetch: Fetch, point: Coordinates, signal: AbortSignal) =>
  ask<MapStationsResult>(fetch, "/forecast/maps/stations", point, "stations", signal);
