"use server";
// Entry point: the dashboard's add form action (MEDI-97) and the rows' rename and delete
// (MEDI-98). They run on the Next.js server, which
// passes the session's token to the API's POST /areas; the browser never calls the API
// (ADR-0032). Next.js checks each action's Origin header against the host.
import { revalidatePath } from "next/cache";
import { DASHBOARD_PATH } from "../sign-in/session";
import {
  addArea,
  areaInput,
  CREATE_MESSAGES,
  deleteSaved,
  renameSaved,
  type AddAreaState,
  type RowOutcome,
} from "./areas";
import { withAreas } from "./load";

export async function addAreaAction(
  _previous: AddAreaState,
  form: FormData,
): Promise<AddAreaState> {
  const input = areaInput(form);
  const state = await withAreas((api) => addArea(input, api));
  // The list on the same page shows the new area once the action answers. It is read again too when
  // no answer came back, because the API may have saved the area.
  if (state.saved || state.message === CREATE_MESSAGES.unavailable) revalidatePath(DASHBOARD_PATH);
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
