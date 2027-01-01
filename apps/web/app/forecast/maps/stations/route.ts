// Entry point: GET /forecast/maps/stations?latitude=&longitude=, the snow stations around a point for the
// Maps view (MEDI-811), from the API's GET /snow/stations/map.
import type { NextRequest } from "next/server";
import { pointInQuery } from "../../maps";
import { answerWith } from "../answer";

export const dynamic = "force-dynamic";

export const GET = (request: NextRequest): Promise<Response> =>
  answerWith(request, pointInQuery(request.nextUrl.searchParams), (api, point, signal) =>
    api.getMapStations(point, signal),
  );
