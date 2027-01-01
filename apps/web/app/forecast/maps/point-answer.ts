// What the Maps view's two JSON routes share (MEDI-811): the session, the check of the point in the address,
// and how an answer goes back. The browser never sees the API's address or the session's token (ADR-0032).
// When the browser drops the request, the call to the API is dropped too.
import { NextResponse, type NextRequest } from "next/server";
import { parseCoordinates, type Coordinates } from "../../../lib/coordinates";
import { SignedOutError } from "../../../lib/medi-api-client";
import { areasApi, type AreasApi } from "../../areas/load";
import { SESSION_COOKIE } from "../../sign-in/session";

const answer = (body: object, status = 200) =>
  NextResponse.json(body, { status, headers: { "cache-control": "private, no-store" } });

export async function answerAtPoint(
  request: NextRequest,
  ask: (api: AreasApi, point: Coordinates, signal: AbortSignal) => Promise<object>,
): Promise<Response> {
  const token = request.cookies.get(SESSION_COOKIE)?.value;
  if (!token) return answer({ ok: false }, 401);
  const { searchParams } = request.nextUrl;
  const point = parseCoordinates({
    latitude: searchParams.get("latitude") ?? "",
    longitude: searchParams.get("longitude") ?? "",
  });
  if (!point.ok) return answer({ ok: false }, 400);
  try {
    return answer(await ask(areasApi(token), point.coordinates, request.signal));
  } catch (error) {
    if (error instanceof SignedOutError) return answer({ ok: false }, 401);
    throw error;
  }
}
