"use server";
// Entry point: the forecast page's "Save this area" (MEDI-311), the Areas rows' rename and
// delete (MEDI-98), and the Areas map's place lookup (MEDI-323). They run on the Next.js server, which passes the session's token to the API's
// POST, PATCH and DELETE /areas routes; the browser never calls the API (ADR-0032). Next.js checks
// each action's Origin header against the host.
import { revalidatePath } from "next/cache";
import { parseCoordinates } from "../../lib/coordinates";
import { DASHBOARD_PATH, forecastPath } from "../sign-in/session";
import {
  areaInput,
  deleteSaved,
  renameSaved,
  saveArea,
  type RowOutcome,
  type SaveAreaState,
} from "./areas";
import type { PlaceLookupResult } from "./areas-map";
import {
  ELEVATION_MESSAGES,
  saveElevations,
  type ElevationRow,
  type ElevationsOutcome,
} from "./elevations";
import { withAreas } from "./load";

/**
 * Saves the forecast page's point in one step, named after its place. A signed-out visitor goes
 * to sign in and back to the same forecast.
 */
export async function saveAreaAction(
  _previous: SaveAreaState,
  form: FormData,
): Promise<SaveAreaState> {
  const input = areaInput(form);
  const state = await withAreas((api) => saveArea(input, api), forecastPath(input));
  // The Areas page shows the new area next time. It is read again too when no answer came back,
  // because the API may have saved the area.
  if (state.status === "saved" || state.status === "unconfirmed") revalidatePath(DASHBOARD_PATH);
  return state;
}

/**
 * Rename and delete from a row (MEDI-98). Both answer with what came of it, never an error the
 * page can't show. The list is read again after every answer but a refused name: a delete or
 * rename that got no clear answer may have happened.
 */
export async function renameAreaAction(id: string, name: string): Promise<RowOutcome> {
  const outcome = await withAreas((api) => renameSaved(id, name, api));
  if (outcome !== "refused") revalidatePath(DASHBOARD_PATH);
  return outcome;
}

export async function deleteAreaAction(id: string): Promise<RowOutcome> {
  const outcome = await withAreas((api) => deleteSaved(id, api));
  revalidatePath(DASHBOARD_PATH);
  return outcome;
}

/**
 * "Edit elevations" on a saved area's forecast page (MEDI-350). The rows come from the browser and
 * are checked before the API is called; the API checks them again. The Areas page and the forecast
 * page are read again after any answer from the API, so the switch and the table show what is saved.
 */
export async function setElevationsAction(
  id: string,
  rows: ElevationRow[],
  ownFeet: number,
): Promise<ElevationsOutcome> {
  const outcome = await withAreas((api) => saveElevations(id, rows, ownFeet, api));
  if (outcome.status !== "failed" || outcome.message === ELEVATION_MESSAGES.unavailable) {
    revalidatePath(DASHBOARD_PATH);
    revalidatePath("/forecast");
  }
  return outcome;
}

/**
 * The Areas map's card (MEDI-323): the place name and elevation for a clicked point, from the API's
 * GET /location/forecast-point. One click makes one call; the point is checked first, so an odd one
 * never reaches the API. A signed-out visitor goes to sign in and back to the Areas page.
 */
export async function lookupPlaceAction(
  latitude: unknown,
  longitude: unknown,
): Promise<PlaceLookupResult> {
  const point = parseCoordinates({
    latitude: typeof latitude === "number" ? String(latitude) : "",
    longitude: typeof longitude === "number" ? String(longitude) : "",
  });
  if (!point.ok) return { ok: false, failure: "unavailable" };
  return withAreas((api) => api.lookupPlace(point.coordinates));
}
