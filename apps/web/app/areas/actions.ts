"use server";
// Entry point: the add-place sheet's look-ups and save (MEDI-349), "Save this area" without
// JavaScript (MEDI-311), the Areas rows' rename and delete (MEDI-98), and the Areas map's place
// lookup (MEDI-323). They run on the Next.js server, which passes the session's token to the API's
// POST, PATCH and DELETE /areas routes; the browser never calls the API (ADR-0032). Next.js checks
// each action's Origin header against the host.
import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import type { NearbyPlacesResult } from "../forecast/nearby";
import { DASHBOARD_PATH, forecastPath } from "../sign-in/session";
import {
  addPlace,
  readAddPlace,
  type AddPlaceAnswer,
  type AddPlaceInput,
  type SharedPlacesResult,
} from "./add-place";
import {
  areaInput,
  CREATE_MESSAGES,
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
 * What a Save button posts without JavaScript: the point saved in one step, named after its place.
 * A signed-out visitor goes to sign in and back to the same forecast.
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

/** A point from the browser, checked, so an odd one never reaches the API. */
function pointFrom(latitude: unknown, longitude: unknown): Coordinates | null {
  const point = parseCoordinates({
    latitude: typeof latitude === "number" ? String(latitude) : "",
    longitude: typeof longitude === "number" ? String(longitude) : "",
  });
  return point.ok ? point.coordinates : null;
}

/** The forecast to come back to after a sign-in. */
const forecastAt = ({ latitude, longitude }: Coordinates) =>
  forecastPath({ latitude: String(latitude), longitude: String(longitude) });

/** The add-place sheet (MEDI-349): the shared places within 1 mile of the point. */
export async function sharedPlacesAction(
  latitude: unknown,
  longitude: unknown,
): Promise<SharedPlacesResult> {
  const point = pointFrom(latitude, longitude);
  if (!point) return { ok: false };
  return withAreas((api) => api.getSharedPlaces(point), forecastAt(point));
}

/**
 * The ski areas, passes and peaks within 10 miles of the place. No screen asks for them since
 * MEDI-664; a follow-up offers them after the save.
 */
export async function placesAroundAction(
  latitude: unknown,
  longitude: unknown,
): Promise<NearbyPlacesResult> {
  const point = pointFrom(latitude, longitude);
  if (!point) return { ok: false };
  return withAreas((api) => api.getNearbyPlaces(point), forecastAt(point));
}

/**
 * The sheet's Save area: the place, its name, its elevations and any nearby places. When all of them are
 * saved it goes to the new area's forecast page. Otherwise it answers with what happened, and
 * leaves the page as it is: reading the forecast page again would turn its Save into Rename and
 * Delete, and take the sheet and its message with it.
 */
export async function addPlaceAction(input: AddPlaceInput): Promise<AddPlaceAnswer> {
  const checked = readAddPlace(input);
  if (!checked) return { status: "failed", message: CREATE_MESSAGES.invalid_point };
  const outcome = await withAreas((api) => addPlace(checked, api), forecastAt(checked));
  if (outcome.status !== "saved") return outcome;
  revalidatePath(DASHBOARD_PATH);
  redirect(outcome.href);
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
  const point = pointFrom(latitude, longitude);
  if (!point) return { ok: false, failure: "unavailable" };
  return withAreas((api) => api.lookupPlace(point));
}
