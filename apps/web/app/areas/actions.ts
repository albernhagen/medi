"use server";
// Entry point: the forecast page's "Save this area" (MEDI-311) and the Areas rows' rename and
// delete (MEDI-98). They run on the Next.js server, which passes the session's token to the API's
// POST, PATCH and DELETE /areas routes; the browser never calls the API (ADR-0032). Next.js checks
// each action's Origin header against the host.
import { revalidatePath } from "next/cache";
import { DASHBOARD_PATH, forecastPath } from "../sign-in/session";
import {
  areaInput,
  CREATE_MESSAGES,
  deleteSaved,
  renameSaved,
  saveArea,
  type RowOutcome,
  type SaveAreaState,
} from "./areas";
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
  const unconfirmed = state.status === "failed" && state.message === CREATE_MESSAGES.unavailable;
  if (state.status === "saved" || unconfirmed) revalidatePath(DASHBOARD_PATH);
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
