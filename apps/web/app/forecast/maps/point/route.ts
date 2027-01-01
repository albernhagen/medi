// Entry point: GET /forecast/maps/point, NOAA's snow depth and water at one point, which the Maps view asks
// for the area's own point and for each place pressed on its map (MEDI-811).
import type { NextRequest } from "next/server";
import { answerAtPoint } from "../point-answer";

export const dynamic = "force-dynamic";

export const GET = (request: NextRequest): Promise<Response> =>
  answerAtPoint(request, (api, point, signal) => api.getSnowPoint(point, signal));
