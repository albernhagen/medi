// Entry point: GET /forecast/maps/tiles/{layer}/{z}/{x}/{y}, one picture of NOAA's snow for the Maps view
// (MEDI-811), from the API's GET /snow/map. The map library asks for the ones in view.
import type { NextRequest } from "next/server";
import { snowTile, type SnowTileResult } from "../../../../../../maps";
import { answerWith, refuse } from "../../../../../answer";

export const dynamic = "force-dynamic";

/** As long as the API lets a browser keep one: NOAA's next analysis is looked for hourly. */
const KEEP = "private, max-age=3600";

function picture(result: SnowTileResult): Response {
  if (result.ok) {
    const headers = {
      "content-type": "image/png",
      "cache-control": KEEP,
      "x-content-type-options": "nosniff",
    };
    return new Response(result.picture, { headers });
  }
  // The map reads only the status: a tile held back by the limit isn't NOAA failing.
  if (!("failure" in result)) return refuse(502);
  const wait = result.retryAfterSeconds;
  return refuse(429, result, wait === null ? {} : { "retry-after": String(wait) });
}

export async function GET(
  request: NextRequest,
  { params }: { params: Promise<{ layer: string; z: string; x: string; y: string }> },
): Promise<Response> {
  const tile = snowTile(await params);
  return answerWith(request, tile, (api, asked, signal) => api.getSnowTile(asked, signal), picture);
}
