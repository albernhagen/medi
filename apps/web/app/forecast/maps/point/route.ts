// Entry point: GET /forecast/maps/point?latitude=&longitude=, NOAA's snow at a point for a card on the
// Maps view (MEDI-811), from the API's GET /snow/map/point.
import type { NextRequest } from "next/server";
import { pointInQuery } from "../../maps";
import { answerWith } from "../answer";

export const dynamic = "force-dynamic";

export const GET = (request: NextRequest): Promise<Response> =>
  answerWith(request, pointInQuery(request.nextUrl.searchParams), (api, point, signal) =>
    api.getSnowPoint(point, signal),
  );
