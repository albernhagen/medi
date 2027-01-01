// Entry point: GET /areas/avalanches, which the Areas map's Avalanches layer asks each time the map stops
// (MEDI-695). It checks the query, asks the API's GET /avalanche/map on the server with the session's
// token and answers JSON. The browser never sees the API's address or the token (ADR-0032). When the
// browser drops the request, the call to the API is dropped too.
import { NextResponse, type NextRequest } from "next/server";
import { SignedOutError } from "../../../lib/medi-api-client";
import { SESSION_COOKIE } from "../../sign-in/session";
import { readQuery, type AvalancheMapResult } from "../avalanche-layer";
import { areasApi } from "../load";

export const dynamic = "force-dynamic";

// The answer depends on the account (CAIC's avalanches go to its readers only): no cache may share it.
const answer = (body: AvalancheMapResult, status = 200) =>
  NextResponse.json(body, { status, headers: { "cache-control": "private, no-store" } });

export async function GET(request: NextRequest): Promise<Response> {
  const token = request.cookies.get(SESSION_COOKIE)?.value;
  if (!token) return answer({ ok: false }, 401);
  const query = readQuery(request.nextUrl.searchParams);
  if (!query) return answer({ ok: false }, 400);
  try {
    return answer(await areasApi(token).getAvalancheMap(query, request.signal));
  } catch (error) {
    if (error instanceof SignedOutError) return answer({ ok: false }, 401);
    throw error;
  }
}
