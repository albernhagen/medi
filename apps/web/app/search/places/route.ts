// Entry point: GET /search/places?q=, which the header search box asks as the user types
// (MEDI-310, ADR-0128). It reads the session cookie, asks the API on the server and answers the
// places as JSON. The browser never sees the API's address or the session token.
import { NextResponse, type NextRequest } from "next/server";
import { SESSION_COOKIE } from "../../sign-in/session";
import { searchWithToken, type SessionSearch } from "../load";
import { searchQuery } from "../places";

export const dynamic = "force-dynamic";

/** The HTTP status for each answer: the box reads the body, so only a lost session is not 200. */
export function searchStatus(result: SessionSearch): number {
  return !result.ok && result.failure === "signed_out" ? 401 : 200;
}

export async function GET(request: NextRequest): Promise<Response> {
  const query = searchQuery(request.nextUrl.searchParams.get("q"));
  const result = await searchWithToken(request.cookies.get(SESSION_COOKIE)?.value, query);
  const body =
    !result.ok && result.failure === "signed_out" ? { ok: false, failure: "signed_out" } : result;
  return NextResponse.json(body, {
    status: searchStatus(result),
    headers: { "cache-control": "private, no-store" },
  });
}
