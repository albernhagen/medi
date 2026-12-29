// Entry point helper for the search box's route (/search/places) and the results page (/search):
// read the session cookie on the Next.js server and ask the API's GET /places/search with its
// token. The browser calls only these Medi routes, never the API (ADR-0032, ADR-0128).
import { cookies } from "next/headers";
import { createMediApiClient, SignedOutError } from "../../lib/medi-api-client";
import { SESSION_COOKIE } from "../sign-in/session";
import { searchable, type PlaceSearchResult, type PlaceSearchSource } from "./places";

/** A search answer, or no session (none, or the API refused it). */
export type SessionSearch =
  PlaceSearchResult | { ok: false; failure: "signed_out"; reason: "expired" | "not-invited" };

/** Whether the request carries a session cookie; the API still checks the token itself. */
export async function hasSession(): Promise<boolean> {
  return Boolean((await cookies()).get(SESSION_COOKIE)?.value);
}

/** Searches with the session cookie of the page's request. */
export async function searchForSession(query: string): Promise<SessionSearch> {
  return searchWithToken((await cookies()).get(SESSION_COOKIE)?.value, query);
}

/** Searches with a session token. A query too short to search never reaches the API. */
export async function searchWithToken(
  token: string | undefined,
  query: string,
  source: (token: string) => PlaceSearchSource = placesApi,
): Promise<SessionSearch> {
  if (!token) return { ok: false, failure: "signed_out", reason: "expired" };
  if (!searchable(query)) return { ok: true, places: [] };
  try {
    return await source(token).searchPlaces(query);
  } catch (error) {
    if (error instanceof SignedOutError) {
      return { ok: false, failure: "signed_out", reason: error.reason };
    }
    throw error;
  }
}

function placesApi(token: string): PlaceSearchSource {
  return createMediApiClient({
    baseUrl: process.env.MEDI_API_URL,
    audience: process.env.MEDI_API_AUDIENCE,
    fetch: (url, init) => fetch(url, init),
    token,
    log: (message) => console.error(`[search] ${message}`),
  });
}
