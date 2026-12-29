// Adapter for the browser: the header search box asks Medi's own GET /search/places, never the API
// (ADR-0032, ADR-0128). fetch is passed in so unit tests run without a network.
import { toPlaces, type PlaceSearchResult } from "../app/search/places";

type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

/** A search answer, or a session that has ended, which sends the user to sign in. */
export type BoxSearchResult = PlaceSearchResult | { ok: false; failure: "signed_out" };

export const SEARCH_ROUTE = "/search/places";

/** How long the box waits for Medi's route; the route itself waits 5 seconds for the API. */
export const BOX_TIMEOUT_MS = 8_000;

const unavailable = { ok: false, failure: "unavailable" } as const;

/**
 * Asks Medi's search route. A failed call, an odd body or a timeout is "unavailable"; `signal`
 * lets the box drop a search the user has typed past.
 */
export async function searchFromBrowser(
  fetch: Fetch,
  query: string,
  signal?: AbortSignal,
): Promise<BoxSearchResult> {
  const timeout = AbortSignal.timeout(BOX_TIMEOUT_MS);
  let response: Response;
  try {
    response = await fetch(`${SEARCH_ROUTE}?${new URLSearchParams({ q: query })}`, {
      headers: { accept: "application/json" },
      credentials: "same-origin",
      signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
    });
  } catch {
    return unavailable;
  }
  if (response.status === 401) return { ok: false, failure: "signed_out" };
  if (!response.ok) return unavailable;
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    return unavailable;
  }
  if (typeof body !== "object" || body === null) return unavailable;
  const record = body as Record<string, unknown>;
  if (record.ok === false && record.failure === "rate_limited") {
    return { ok: false, failure: "rate_limited" };
  }
  if (record.ok !== true) return unavailable;
  const places = toPlaces(record);
  return places ? { ok: true, places } : unavailable;
}
