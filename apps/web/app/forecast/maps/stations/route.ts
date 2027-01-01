// Entry point: GET /forecast/maps/stations, every snow station round the area's point, which the Maps view
// asks once when it opens (MEDI-811).
import type { NextRequest } from "next/server";
import { answerAtPoint } from "../point-answer";

export const dynamic = "force-dynamic";

export const GET = (request: NextRequest): Promise<Response> =>
  answerAtPoint(request, (api, point, signal) => api.getMapStations(point, signal));
