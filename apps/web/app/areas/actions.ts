"use server";
// Entry point: the add-place sheet's look-ups and save (MEDI-349), "Save this area" without
// JavaScript (MEDI-311), the Areas rows' rename and delete (MEDI-98), and the Areas map's place
// lookup (MEDI-323). They run on the Next.js server, which passes the session's token to the API's
// POST, PATCH and DELETE /areas routes; the browser never calls the API (ADR-0032). Next.js checks
// each action's Origin header against the host.
import { revalidatePath } from "next/cache";
import { parseCoordinates, type Coordinates } from "../../lib/coordinates";
import type { UnitSystem } from "../../lib/units";
import { DASHBOARD_PATH, forecastPath } from "../sign-in/session";
import {
  addNearby,
  addPlace,
  nearbyOfficial,
  readAddPlace,
  readNearby,
  type AddNearbyAnswer,
  type AddPlaceAnswer,
  type AddPlaceInput,
  type NearbyInput,
  type SharedPlace,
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
  saveDefault,
  saveElevations,
  type DefaultOutcome,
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
 * "Edit elevations" on a saved area's forecast page (MEDI-350). The rows come from the browser, in
 * feet whatever the account's units, which only decide how a refusal is worded (MEDI-899). They are
 * checked before the API is called; the API checks them again. The Areas page and the forecast
 * page are read again after any answer from the API, so the switch and the table show what is saved.
 */
export async function setElevationsAction(
  id: string,
  rows: ElevationRow[],
  ownFeet: number,
  units: UnitSystem,
): Promise<ElevationsOutcome> {
  const outcome = await withAreas((api) => saveElevations(id, rows, ownFeet, api, units));
  if (outcome.status !== "failed" || outcome.message === ELEVATION_MESSAGES.unavailable) {
    revalidatePath(DASHBOARD_PATH);
    revalidatePath("/forecast");
  }
  return outcome;
}

/**
 * "Make default" on a saved area's forecast page (MEDI-653). Once saved, the forecast page and the
 * Areas page are read again, so the page's own answer marks the new default. When it isn't, nothing
 * is read again: the page keeps the default it shows and says so. `units` words the answer as the page is.
 */
export async function setDefaultElevationAction(
  id: string,
  feet: number,
  units: UnitSystem,
): Promise<DefaultOutcome> {
  const outcome = await withAreas((api) => saveDefault(id, feet, api, units));
  if (outcome.saved) {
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

/** The add-place sheet (MEDI-349): the official places within 1 mile of the point. */
export async function sharedPlacesAction(
  latitude: unknown,
  longitude: unknown,
): Promise<SharedPlacesResult> {
  const point = pointFrom(latitude, longitude);
  if (!point) return { ok: false };
  return withAreas((api) => api.getSharedPlaces(point), forecastAt(point));
}

/** The official places near the area just saved that the user doesn't have (MEDI-846). */
export async function officialNearAction(
  latitude: unknown,
  longitude: unknown,
): Promise<SharedPlace[]> {
  const point = pointFrom(latitude, longitude);
  if (!point) return [];
  return withAreas((api) => nearbyOfficial(point, api), forecastAt(point));
}

/**
 * The sheet's Save area: the place, its name and its elevations. It answers with what happened and
 * refreshes nothing: reading the forecast page again would turn its Save into Rename and Delete, and
 * take the sheet with it. The sheet's Done loads the new area's forecast page as a whole, so
 * every page opened after it is read again.
 */
export async function addPlaceAction(input: AddPlaceInput): Promise<AddPlaceAnswer> {
  const checked = readAddPlace(input);
  if (!checked) return { status: "failed", message: CREATE_MESSAGES.invalid_point };
  return withAreas((api) => addPlace(checked, api), forecastAt(checked));
}

/** Add, beside a nearby place once the first area is saved (MEDI-665). It refreshes nothing either. */
export async function addNearbyAction(input: NearbyInput): Promise<AddNearbyAnswer> {
  const place = readNearby(input);
  if (!place) return { status: "failed", message: CREATE_MESSAGES.invalid_point };
  return withAreas((api) => addNearby(place, api), forecastAt(place));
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
