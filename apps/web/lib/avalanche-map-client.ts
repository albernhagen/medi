// Adapter for the browser: the Areas map's Avalanches layer asks Medi's own GET /areas/avalanches, never
// the API (ADR-0032), as the search box does (places-client.ts). It is a route and not a server action so
// that a request the map has moved past can be cancelled: the browser sends server actions one at a time.
import type { AvalancheMapResult } from "../app/areas/avalanche-layer";

type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

/** An answer, or a session that has ended, which sends the user to sign in. */
export type BrowserMapResult = AvalancheMapResult | "signed_out";

export const AVALANCHES_ROUTE = "/areas/avalanches";

/** How long the map waits for Medi's route; the route waits 5 seconds less for the API. */
export const LAYER_TIMEOUT_MS = 35_000;

/**
 * Asks Medi's route with a query made by queryParams. The route has already checked the API's answer field
 * by field, so only the envelope is checked here. A failed call, an odd body or a timeout is `ok: false`.
 */
export async function avalanchesFromBrowser(
  fetch: Fetch,
  query: string,
  signal: AbortSignal,
): Promise<BrowserMapResult> {
  let body: unknown;
  try {
    const response = await fetch(`${AVALANCHES_ROUTE}?${query}`, {
      headers: { accept: "application/json" },
      credentials: "same-origin",
      signal: AbortSignal.any([signal, AbortSignal.timeout(LAYER_TIMEOUT_MS)]),
    });
    // With no session cookie left, proxy.ts answers with a redirect to sign-in instead of a 401.
    if (response.status === 401 || response.redirected) return "signed_out";
    if (!response.ok) return { ok: false };
    body = await response.json();
  } catch {
    return { ok: false };
  }
  const answer = body as Partial<Record<"ok" | "failure" | "map", unknown>> | null;
  if (answer?.ok === true && answer.map) return body as AvalancheMapResult;
  return answer?.failure === "rate_limited" ? (body as AvalancheMapResult) : { ok: false };
}
