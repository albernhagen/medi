// Entry point: GET /forecast/maps/snow/{layer}/{z}/{x}/{y}, one picture of NOAA's snow for the Maps view's
// map (MEDI-811). It checks the address, asks the API on the server with the session's token and passes
// the picture on. The browser never sees the API's address or the token (ADR-0032). `at` in the query is the
// analysis's time: it only makes a new analysis a new address, so nothing reads it here.
import type { NextRequest } from "next/server";
import { SignedOutError } from "../../../../../../../../lib/medi-api-client";
import { areasApi } from "../../../../../../../areas/load";
import { SESSION_COOKIE } from "../../../../../../../sign-in/session";
import { readTile } from "../../../../../../maps";

export const dynamic = "force-dynamic";

/** The browser keeps a picture for an hour, as long as the API goes between two looks for a new one. */
const KEEP = "private, max-age=3600";

const refusal = (status: number, retryAfterSeconds: number | null = null) =>
  new Response(null, {
    status,
    headers: {
      "cache-control": "private, no-store",
      ...(retryAfterSeconds === null ? {} : { "retry-after": String(retryAfterSeconds) }),
    },
  });

export async function GET(
  request: NextRequest,
  { params }: { params: Promise<Record<"layer" | "z" | "x" | "y", string>> },
): Promise<Response> {
  const token = request.cookies.get(SESSION_COOKIE)?.value;
  if (!token) return refusal(401);
  const tile = readTile(await params);
  if (!tile) return refusal(400);
  try {
    const result = await areasApi(token).getSnowTile(tile, request.signal);
    if (!result.ok) {
      return "failure" in result ? refusal(429, result.retryAfterSeconds) : refusal(502);
    }
    return new Response(result.png, {
      headers: {
        "content-type": "image/png",
        "cache-control": KEEP,
        "x-content-type-options": "nosniff",
      },
    });
  } catch (error) {
    if (error instanceof SignedOutError) return refusal(401);
    throw error;
  }
}
