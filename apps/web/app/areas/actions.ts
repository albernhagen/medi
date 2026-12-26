"use server";
// Entry point: the dashboard's add form action (MEDI-97). It runs on the Next.js server, which
// passes the session's token to the API's POST /areas; the browser never calls the API
// (ADR-0032). Next.js checks each action's Origin header against the host.
import { revalidatePath } from "next/cache";
import { DASHBOARD_PATH } from "../sign-in/session";
import { addArea, areaInput, type AddAreaState } from "./areas";
import { withAreas } from "./load";

export async function addAreaAction(
  _previous: AddAreaState,
  form: FormData,
): Promise<AddAreaState> {
  const input = areaInput(form);
  const state = await withAreas((api) => addArea(input, api));
  // The list on the same page shows the new area once the action answers.
  if (state.saved) revalidatePath(DASHBOARD_PATH);
  return state;
}
